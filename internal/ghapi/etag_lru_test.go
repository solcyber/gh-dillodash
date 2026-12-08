package ghapi

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestETagCacheKeepsA304URLThroughChurn: a URL that answers 304 on every
// refresh is in use, so a thousand one-off reads in between do not push
// it out of the cache: each of its reads still sends If-None-Match.
func TestETagCacheKeepsA304URLThroughChurn(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	var stableSent []string
	s.handle("GET", "/stable", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		stableSent = append(stableSent, r.Header.Get("If-None-Match"))
		mu.Unlock()
		if r.Header.Get("If-None-Match") == `"s1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"s1"`)
		io.WriteString(w, `{"stable":true}`)
	})
	s.handle("GET", "/churn", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"`+r.URL.RawQuery+`"`)
		io.WriteString(w, `{"churn":true}`)
	})
	c := s.client(t)
	ctx := context.Background()
	stable := c.restURL("stable")
	for i := range 1000 {
		if i%10 == 0 {
			if b, err := c.getCached(ctx, stable, acceptJSON); err != nil || string(b) != `{"stable":true}` {
				t.Fatalf("stable read %d: %q %v", i, b, err)
			}
		}
		if _, err := c.getCached(ctx, c.restURL("churn?i="+strings.Repeat("x", i%7)+strconv.Itoa(i)), acceptJSON); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.getCached(ctx, stable, acceptJSON); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for i, h := range stableSent[1:] {
		if h != `"s1"` {
			t.Fatalf("stable read %d sent If-None-Match %q: evicted while in use", i+1, h)
		}
	}
	if n, _ := c.etags.size(); n > etagMax {
		t.Errorf("%d entries, bound %d", n, etagMax)
	}
}

// TestETagCacheByteBound: the bodies kept never pass etagMaxBytes, and a
// body over etagMaxBody is not kept at all (its next read is plain).
func TestETagCacheByteBound(t *testing.T) {
	var c etagCache
	body := make([]byte, 600<<10)
	for i := range 200 {
		c.put("k"+strconv.Itoa(i), `"e"`, body)
		if _, b := c.size(); b > etagMaxBytes {
			t.Fatalf("after %d puts the cache holds %d bytes, bound %d", i+1, b, etagMaxBytes)
		}
	}
	if _, ok := c.get("k199"); !ok {
		t.Error("the newest entry went")
	}
	if _, ok := c.get("k0"); ok {
		t.Error("the oldest entry stayed past the byte bound")
	}
	c.put("runs", `"r"`, make([]byte, 1<<20)) // a page of 100 workflow runs
	if _, ok := c.get("runs"); !ok {
		t.Error("a page of runs was not cached")
	}
	c.put("big", `"b"`, make([]byte, etagMaxBody+1))
	if _, ok := c.get("big"); ok {
		t.Error("a body over etagMaxBody was cached")
	}
	// a resource that grew past the cap drops its old, smaller answer
	c.put("grow", `"g1"`, []byte("small"))
	c.put("grow", `"g2"`, make([]byte, etagMaxBody+1))
	if _, ok := c.get("grow"); ok {
		t.Error("an outgrown entry kept its stale validator")
	}
}

// TestETagCacheBigBodyIsUnconditional: over HTTP, a URL whose body is
// over etagMaxBody is read again without If-None-Match.
func TestETagCacheBigBodyIsUnconditional(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	var sent []string
	big := `"` + strings.Repeat("x", etagMaxBody) + `"`
	s.handle("GET", "/big", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.Header.Get("If-None-Match"))
		mu.Unlock()
		w.Header().Set("ETag", `"b1"`)
		io.WriteString(w, big)
	})
	c := s.client(t)
	for range 2 {
		if b, err := c.getCached(context.Background(), c.restURL("big"), acceptJSON); err != nil || len(b) != len(big) {
			t.Fatalf("len %d err %v", len(b), err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 || sent[1] != "" {
		t.Errorf("If-None-Match sent %q", sent)
	}
}
