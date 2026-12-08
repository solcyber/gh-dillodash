package ghapi

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"
)

// TestCompareCountsAsksOneCommit: CompareCounts asks for one commit a
// page and reads the counts; Compare still asks for 250 and reads them.
func TestCompareCountsAsksOneCommit(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	var perPage []string
	s.handle("GET", "/repos/acme/web/compare/main...stage", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		perPage = append(perPage, r.URL.Query().Get("per_page"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ahead_by":4,"behind_by":1,"total_commits":4,"commits":[{"sha":"c1","commit":{"message":"one"}}]}`)
	})
	c := s.client(t)
	got, err := c.CompareCounts(context.Background(), webRepo, "main", "stage")
	if err != nil || got.AheadBy != 4 || got.BehindBy != 1 || got.TotalCommits != 4 {
		t.Fatalf("CompareCounts %+v %v", got, err)
	}
	full, err := c.Compare(context.Background(), webRepo, "main", "stage")
	if err != nil || full.AheadBy != 4 || len(full.Commits) != 1 {
		t.Fatalf("Compare %+v %v", full, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(perPage) != 2 || perPage[0] != "1" || perPage[1] != "250" {
		t.Errorf("per_page asked %q, want [1 250]", perPage)
	}
}
