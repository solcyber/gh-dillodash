package ghapi

import (
	"container/list"
	"context"
	"errors"
	"net/http"
	"sync"

	"golang.org/x/sync/singleflight"
)

// maxInFlight caps the requests one client has open at once, whoever
// sends them: the refresh runs its reads side by side, and GitHub's
// secondary limits frown on many concurrent requests from one token.
const maxInFlight = 8

// etagMax bounds the conditional-GET cache by entries, etagMaxBytes by
// the bodies it holds; past either the least recently used entries go
// (a refresh reads well under a hundred distinct URLs). etagMaxBody is
// the largest body kept: a bigger one (a compare listing hundreds of
// files with their patches) is not cached, so its next read is
// unconditional and costs what a first read does. It is above a page of
// 100 workflow runs (each run carries two whole repository objects, a
// page is about a megabyte): those are read every refresh, and their
// 304s are most of what the cache saves.
const (
	etagMax      = 512
	etagMaxBytes = 32 << 20
	etagMaxBody  = 2 << 20
)

// etagEntry is a GET's last 200: its validator and body.
type etagEntry struct {
	key  string
	etag string
	body []byte
}

// etagCache remembers the ETag and body of each REST GET, so the next
// read of the same URL asks If-None-Match: a 304 costs no rate limit
// and carries no body. It is a least-recently-used cache: each read of
// an entry (its If-None-Match, answered 304 or not) moves it to the
// front, so the stable URLs a refresh asks every time stay while one-off
// reads age out.
type etagCache struct {
	mu    sync.Mutex
	m     map[string]*list.Element // of etagEntry
	order list.List                // front: most recently used
	bytes int
}

func (c *etagCache) get(key string) (etagEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.m[key]
	if !ok {
		return etagEntry{}, false
	}
	c.order.MoveToFront(el)
	return el.Value.(etagEntry), true
}

func (c *etagCache) put(key, etag string, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*list.Element{}
	}
	if el, ok := c.m[key]; ok {
		// replaced, or dropped: an old validator would only earn a 200
		c.remove(el)
	}
	if etag == "" || len(body) > etagMaxBody {
		return
	}
	for c.order.Len() > 0 && (c.order.Len() >= etagMax || c.bytes+len(body) > etagMaxBytes) {
		c.remove(c.order.Back())
	}
	c.m[key] = c.order.PushFront(etagEntry{key: key, etag: etag, body: body})
	c.bytes += len(body)
}

// size is the entries held and the bytes of their bodies.
func (c *etagCache) size() (entries, bytes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m), c.bytes
}

// remove drops one entry; c.mu is held.
func (c *etagCache) remove(el *list.Element) {
	e := c.order.Remove(el).(etagEntry)
	delete(c.m, e.key)
	c.bytes -= len(e.body)
}

// sharedKey is the context key of a Shared.
type sharedKey struct{}

// Shared lets the reads of one refresh share their answers: a REST GET
// of a URL another reader already fetched (or is fetching) in the same
// refresh returns that answer instead of asking again. Two workflows
// reading the same compare and tags then cost one request. It lives
// only as long as the context it rides on, so an action's reads (after
// it changed something) always go to GitHub.
type Shared struct {
	g  singleflight.Group
	mu sync.Mutex
	m  map[string][]byte
}

// WithShared returns ctx carrying a fresh Shared: the refresh worker
// wraps each refresh's context in one.
func WithShared(ctx context.Context) context.Context {
	return context.WithValue(ctx, sharedKey{}, &Shared{m: map[string][]byte{}})
}

func sharedFrom(ctx context.Context) *Shared {
	s, _ := ctx.Value(sharedKey{}).(*Shared)
	return s
}

// getShared is a REST GET's body: from the refresh's Shared when the
// context has one, else fetched (conditionally, through the ETag cache).
func (c *GitHub) getShared(ctx context.Context, rawURL, accept string) ([]byte, error) {
	s := sharedFrom(ctx)
	if s == nil {
		return c.getCached(ctx, rawURL, accept)
	}
	key := accept + " " + rawURL
	s.mu.Lock()
	body, ok := s.m[key]
	s.mu.Unlock()
	if ok {
		return body, nil
	}
	v, err, _ := s.g.Do(key, func() (any, error) {
		b, err := c.getCached(ctx, rawURL, accept)
		if err != nil {
			if ctx.Err() != nil {
				return nil, leaderCancelled{err}
			}
			return nil, err
		}
		s.mu.Lock()
		s.m[key] = b
		s.mu.Unlock()
		return b, nil
	})
	if err != nil {
		var lc leaderCancelled
		if errors.As(err, &lc) {
			if ctx.Err() == nil {
				// the reader that went first was canceled (a workflow
				// stopped by another's rate limit); this one wasn't, so
				// it asks for itself
				return c.getCached(ctx, rawURL, accept)
			}
			return nil, lc.err
		}
		return nil, err
	}
	return v.([]byte), nil
}

// leaderCancelled is a shared GET that failed because the context of the
// reader that set it off ended, not because GitHub answered so.
type leaderCancelled struct{ err error }

func (e leaderCancelled) Error() string { return e.err.Error() }
func (e leaderCancelled) Unwrap() error { return e.err }

// getCached is a conditional GET: If-None-Match with the last ETag the
// URL answered, and the remembered body on a 304.
func (c *GitHub) getCached(ctx context.Context, rawURL, accept string) ([]byte, error) {
	return c.getCachedIn(ctx, &c.etags, rawURL, accept)
}

// getCachedIn is getCached through the given ETag cache. Every cache
// is in memory only: nothing a GET answered is written to disk. A body
// over etagMaxBody is not kept, so that URL is read unconditionally.
func (c *GitHub) getCachedIn(ctx context.Context, etags *etagCache, rawURL, accept string) ([]byte, error) {
	key := accept + " " + rawURL
	var hdr map[string]string
	prev, ok := etags.get(key)
	if ok {
		hdr = map[string]string{"If-None-Match": prev.etag}
	}
	body, h, err := c.doH(ctx, http.MethodGet, rawURL, nil, accept, hdr)
	if err != nil {
		if e, isE := AsError(err); isE && e.Status == http.StatusNotModified && ok {
			return prev.body, nil
		}
		return nil, err
	}
	if h != nil {
		etags.put(key, h.Get("ETag"), body)
	}
	return body, nil
}

// acquire takes one of the client's request slots, or gives up when ctx
// ends first.
func (c *GitHub) acquire(ctx context.Context) error {
	if c.slots == nil {
		return nil
	}
	select {
	case c.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *GitHub) release() {
	if c.slots != nil {
		<-c.slots
	}
}
