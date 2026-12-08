package ghapi

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestSearchesThatDropRowsReadNumbersFirst: once a read of the
// requested_orgs searches finds PRs of a repo the list reads in full
// (keep drops them), the next reads go numbers first and fetch rows
// only for the PRs kept; the rows and notes are the same. A read that
// finds nothing to drop sends the next one whole again.
func TestSearchesThatDropRowsReadNumbersFirst(t *testing.T) {
	// twenty PRs of the skipped repo, three of another
	hits := append(hitsIn("acme/infra", 1, 20), hitsIn("acme/web-portal", 101, 103)...)
	ss := newSearchServer(t, hits)
	ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeSearchJSON(hits)) }
	c := ss.client(t)
	read := func() ListResult {
		t.Helper()
		out, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, []model.Repo{infra})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	numbers := func(out ListResult) []string {
		var n []string
		for _, p := range out.PRs {
			n = append(n, p.Ident().String())
		}
		return n
	}
	first := read()
	if reqs := ss.requests(); len(reqs) != 1 || reqs[0] != "s0" {
		t.Fatalf("the first read is whole: %v", reqs)
	}
	second := read()
	reqs := ss.requests()
	if count(reqs, "s0") != 0 || count(reqs, "t0") != 1 || count(reqs, "h0") != 1 {
		t.Fatalf("the next read is numbers first: %v", reqs)
	}
	for _, r := range reqs {
		if strings.HasPrefix(r, "h0") && r != "h0:PR_101 PR_102 PR_103" {
			t.Errorf("rows only for the PRs kept: %s", r)
		}
	}
	if !reflect.DeepEqual(numbers(first), numbers(second)) || len(second.PRs) != 3 ||
		!reflect.DeepEqual(first.Notes, second.Notes) || first.Partial != second.Partial || first.Capped != second.Capped {
		t.Errorf("same rows and notes: %v %v / %v %v", numbers(first), first.Notes, numbers(second), second.Notes)
	}
	// nothing to drop any more: the read after is whole again
	few := hitsIn("acme/web-portal", 101, 103)
	ss.set(func() {
		ss.hits = few
		ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeSearchJSON(few)) }
	})
	read()
	ss.requests()
	read()
	if reqs := ss.requests(); len(reqs) != 1 || reqs[0] != "s0" {
		t.Errorf("searches that drop nothing are one request again: %v", reqs)
	}
}
