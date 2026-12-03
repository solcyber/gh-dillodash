package ghapi

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestEnvironmentsConditional: a repo's environments read again send
// If-None-Match, and a 304 answers with the environments read before;
// they are kept apart from the refresh's own conditional reads.
func TestEnvironmentsConditional(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	var sent []string
	s.handle("GET", "/repos/acme/web/environments", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, r.Header.Get("If-None-Match"))
		if r.Header.Get("If-None-Match") == `"e1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"e1"`)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"environments":[{"id":5,"name":"prod"}]}`)
	})
	c := s.client(t)
	for range 2 {
		envs, err := c.Environments(context.Background(), webRepo)
		if err != nil || len(envs) != 1 || envs[0].Name != "prod" {
			t.Fatalf("envs %+v err %v", envs, err)
		}
	}
	mu.Lock()
	if len(sent) != 2 || sent[0] != "" || sent[1] != `"e1"` {
		t.Errorf("If-None-Match sent %q", sent)
	}
	mu.Unlock()
	if _, ok := c.etags.get(acceptJSON + " " + c.restURL(repoPath(webRepo, "environments?per_page=100"))); ok {
		t.Error("discovery's read went into the refresh's cache")
	}
}

// TestCIFallbackKeysByRepo: one head sha in two repos is two entries
// (two reads), and Prune keeps exactly the heads in view.
func TestCIFallbackKeysByRepo(t *testing.T) {
	f := &CIFallback{}
	s := &runsScript{runs: []model.WorkflowRun{run("p", "plan", "completed", "success")}}
	a := &model.PR{Repo: infra, Number: 1, HeadRefOid: "same"}
	b := &model.PR{Repo: portal, Number: 1, HeadRefOid: "same"}
	if _, _, err := f.Annotate(context.Background(), time.Now(), []*model.PR{a, b}, s.fetch); err != nil || s.calls != 2 {
		t.Fatalf("one sha in two repos: %d reads, %v", s.calls, err)
	}
	if _, _, live, _ := f.AnnotatePart(context.Background(), time.Now(), []*model.PR{a}, s.fetch); !live[CIKey(infra, "same")] || len(live) != 1 {
		t.Errorf("live %v", live)
	}
	f.Prune(map[string]bool{CIKey(infra, "same"): true})
	f.mu.Lock()
	_, keptA := f.cache[CIKey(infra, "same")]
	_, keptB := f.cache[CIKey(portal, "same")]
	f.mu.Unlock()
	if !keptA || keptB {
		t.Errorf("after Prune: in view kept %v, out of view kept %v", keptA, keptB)
	}
}
