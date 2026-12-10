package promote

import (
	"fmt"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// pathsKey keys a merged PR's changed paths by its merge commit.
func pathsKey(repo model.Repo, p *model.PR) string {
	return fmt.Sprintf("%s#%d@%s", repo, p.Number, mergeOid(p))
}

// pathsHit is a PR's kept paths: hit false when never read; ok false
// when read but not whole (more than one read returns, or a rename) or
// empty, which proves nothing.
func (w *Workflow) pathsHit(repo model.Repo, p *model.PR) (paths []string, ok, hit bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	v, hit := w.paths[pathsKey(repo, p)]
	if !hit {
		return nil, false, false
	}
	if !v.Whole() || len(v.Paths) == 0 {
		return nil, false, true
	}
	return append([]string(nil), v.Paths...), true, true
}

// pathsKept is pathsHit without the miss: a PR not read proves nothing.
func (w *Workflow) pathsKept(repo model.Repo, p *model.PR) ([]string, bool) {
	v, ok, _ := w.pathsHit(repo, p)
	return v, ok
}

func (w *Workflow) notePaths(repo model.Repo, p *model.PR, v ghapi.ChangedPaths) {
	if mergeOid(p) == "" {
		return
	}
	v.Paths = append([]string(nil), v.Paths...)
	w.mu.Lock()
	w.paths[pathsKey(repo, p)] = v
	w.mu.Unlock()
}

// blobKey keys an expression's object id by repo.
func blobKey(repo model.Repo, expr string) string {
	return repo.String() + "|" + expr
}

// blobOf is an expression's kept object id; hit false when never read.
func (w *Workflow) blobOf(repo model.Repo, expr string) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	v, hit := w.blobs[blobKey(repo, expr)]
	return v, hit
}

func (w *Workflow) noteBlob(repo model.Repo, expr, oid string) {
	w.mu.Lock()
	w.blobs[blobKey(repo, expr)] = oid
	w.mu.Unlock()
}

// pruneContent keeps only the paths and blobs a repo's Locate asked for
// this refresh: the rest are about PRs that left the lookback or tips
// that moved on.
func (w *Workflow) pruneContent(repo model.Repo, askedPaths, askedBlobs map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	pp, bp := repo.String()+"#", repo.String()+"|"
	for k := range w.paths {
		if strings.HasPrefix(k, pp) && !askedPaths[k] {
			delete(w.paths, k)
		}
	}
	for k := range w.blobs {
		if strings.HasPrefix(k, bp) && !askedBlobs[k] {
			delete(w.blobs, k)
		}
	}
}

// tipRead is the first tier's tip, read at most once a refresh.
type tipRead struct {
	read bool
	oid  string
}

// get is the tip: known false until it was read; "" when the read
// failed.
func (t *tipRead) get() (string, bool) {
	if !t.read {
		return "", false
	}
	return t.oid, true
}
