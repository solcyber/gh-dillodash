package ghapi

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
)

// TestRulesetsConditional: discovery's rulesets read again sends
// If-None-Match, a 304 answers with the rulesets read before, and the
// entry lives in discovery's ETag cache, not the refresh's.
func TestRulesetsConditional(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	var sent []string
	s.handle("GET", "/repos/acme/web/rulesets", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, r.Header.Get("If-None-Match"))
		if r.Header.Get("If-None-Match") == `"r1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"r1"`)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[{"id":3,"name":"Release Standard"}]`)
	})
	c := s.client(t)
	for range 2 {
		rs, err := c.Rulesets(WithShared(context.Background()), webRepo)
		if err != nil || len(rs) != 1 || rs[0].Name != "Release Standard" {
			t.Fatalf("rulesets %+v err %v", rs, err)
		}
	}
	mu.Lock()
	if len(sent) != 2 || sent[0] != "" || sent[1] != `"r1"` {
		t.Errorf("If-None-Match sent %q", sent)
	}
	mu.Unlock()
	key := acceptJSON + " " + c.restURL(repoPath(webRepo, "rulesets"))
	if _, ok := c.etags.get(key); ok {
		t.Error("discovery's read went into the refresh's cache")
	}
	if _, ok := c.discEtags.get(key); !ok {
		t.Error("discovery's read is not in its own cache")
	}
}
