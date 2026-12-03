package ghapi

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// pagedSearch answers every search with total PRs, promoteFirst a page;
// node i belongs to repoOf(i) (nameWithOwner, "" for none). It counts
// the requests and records each search's text.
type pagedSearch struct {
	mu     sync.Mutex
	calls  int
	asked  []string
	total  func(q string) int
	repoOf func(i int) string
}

func (p *pagedSearch) serve(w http.ResponseWriter, req gqlReq) {
	q, _ := req.Variables["q"].(string)
	p.mu.Lock()
	p.calls++
	p.asked = append(p.asked, q)
	p.mu.Unlock()
	total := p.total(q)
	from := 0
	if after, ok := req.Variables["after"].(string); ok {
		fmt.Sscanf(after, "c%d", &from)
	}
	to := min(from+promoteFirst, total, promoteSearchCap)
	var nodes []string
	for i := from; i < to; i++ {
		n := prNode(i + 1)
		if r := p.repoOf(i); r != "" {
			n = strings.TrimSuffix(n, "}") + `,"repository":{"nameWithOwner":"` + r + `"}}`
		}
		nodes = append(nodes, n)
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"data":{"s":{"issueCount":%d,"pageInfo":{"hasNextPage":%v,"endCursor":"c%d"},"nodes":[%s]}}}`, total, to < total && to < promoteSearchCap, to, strings.Join(nodes, ","))
}

// TestPromoteSearchOneRepo: a one-repo search pages by cursor up to
// promoteMax and notes what it left out; its PRs are that repo's even
// without a repository field.
func TestPromoteSearchOneRepo(t *testing.T) {
	s := newServer(t)
	p := &pagedSearch{total: func(string) int { return 260 }, repoOf: func(int) string { return "" }}
	s.setGraphQL(p.serve)
	since := time.Date(2026, 10, 23, 9, 0, 0, 0, time.UTC)
	found, err := s.client(t).PromoteSearch(context.Background(), PromoteQuery{Kind: "first", Repos: []model.Repo{webRepo}, Base: "dev", Since: since})
	if err != nil {
		t.Fatal(err)
	}
	prs := found.PRs[webRepo]
	if len(prs) != promoteMax || p.calls != 2 || len(found.Short) != 0 {
		t.Fatalf("%d PRs in %d calls, short %v", len(prs), p.calls, found.Short)
	}
	if want := "repo:acme/web is:pr is:merged base:dev merged:>=2026-10-23 sort:updated-desc"; p.asked[0] != want {
		t.Errorf("search %q, want %q", p.asked[0], want)
	}
	if prs[199].Number != 200 || prs[199].Repo != webRepo || prs[199].MergeCommit.Oid != "m200" {
		t.Errorf("last PR %+v", prs[199])
	}
	if len(found.Notes[webRepo]) != 1 || !strings.Contains(found.Notes[webRepo][0], "showing 200 of 260") {
		t.Errorf("notes %v", found.Notes)
	}
}

// TestPromoteSearchAcrossRepos: one search reads every repo (a repo:
// qualifier each), pages on past one repo's promoteMax while the
// matches fit, and places each PR in its repository; an exact moment
// is searched to the second.
func TestPromoteSearchAcrossRepos(t *testing.T) {
	s := newServer(t)
	repos := []model.Repo{{Owner: "acme", Name: "api"}, {Owner: "acme", Name: "billing"}, {Owner: "acme", Name: "search"}, {Owner: "acme", Name: "mobile"}}
	p := &pagedSearch{total: func(string) int { return 350 }, repoOf: func(i int) string { return repos[i%len(repos)].String() }}
	s.setGraphQL(p.serve)
	since := time.Date(2026, 12, 3, 4, 5, 6, 0, time.UTC)
	found, err := s.client(t).PromoteSearch(context.Background(), PromoteQuery{Kind: "stage", Repos: repos, Base: "stage", Since: since, Exact: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.calls != 4 {
		t.Errorf("%d requests, want 4 (one search, four pages)", p.calls)
	}
	want := "repo:acme/api repo:acme/billing repo:acme/search repo:acme/mobile is:pr is:merged base:stage merged:>=2026-12-03T04:05:06Z sort:updated-desc"
	for _, q := range p.asked {
		if q != want {
			t.Errorf("search %q, want %q", q, want)
		}
	}
	n := 0
	for _, r := range repos {
		for _, pr := range found.PRs[r] {
			if pr.Repo != r {
				t.Errorf("#%d placed in %s", pr.Number, pr.Repo)
			}
			n++
		}
	}
	if n != 350 || len(found.Short) != 0 || len(found.Notes) != 0 {
		t.Errorf("%d PRs, short %v, notes %v", n, found.Short, found.Notes)
	}
}

// TestPromoteSearchCappedNamesItsRepos: a search of several repos that
// matches more than GitHub answers (1000) reads all 1000, counts each
// repo's matches in one more request, and names Short only the repo
// that came back with fewer than it matches.
func TestPromoteSearchCappedNamesItsRepos(t *testing.T) {
	s := newServer(t)
	var repos []model.Repo
	for _, n := range []string{"a1", "a2", "a3", "a4", "a5", "a6"} {
		repos = append(repos, model.Repo{Owner: "acme", Name: n})
	}
	p := &pagedSearch{total: func(string) int { return 1500 }, repoOf: func(i int) string { return repos[i%len(repos)].String() }}
	var counted []string
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		if _, ok := req.Variables["q0"]; !ok {
			p.serve(w, req)
			return
		}
		// the count: a1 matches 1340, the others what came back
		var parts []string
		for i := range repos {
			q, _ := req.Variables[fmt.Sprintf("q%d", i)].(string)
			counted = append(counted, q)
			n := 100
			if strings.Contains(q, "repo:acme/a1 ") {
				n = 1340
			}
			parts = append(parts, fmt.Sprintf(`"c%d":{"issueCount":%d}`, i, n))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":{%s}}`, strings.Join(parts, ","))
	})
	found, err := s.client(t).PromoteSearch(context.Background(), PromoteQuery{Kind: "first", Repos: repos, Base: "dev", Since: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if p.calls != 10 || len(counted) != len(repos) {
		t.Errorf("%d pages (want 10, up to GitHub's 1000), %d repos counted", p.calls, len(counted))
	}
	n := 0
	for _, prs := range found.PRs {
		n += len(prs)
	}
	if n != promoteSearchCap {
		t.Errorf("%d PRs read, want %d", n, promoteSearchCap)
	}
	if !reflect.DeepEqual(found.Short, []model.Repo{repos[0]}) {
		t.Errorf("short %v, want only acme/a1", found.Short)
	}
}

// TestPromoteSearchSplitsLongQueries: repos whose qualifiers would not
// fit one search's text are read in more than one, each under GitHub's
// 256 characters.
func TestPromoteSearchSplitsLongQueries(t *testing.T) {
	s := newServer(t)
	var repos []model.Repo
	for i := range 12 {
		repos = append(repos, model.Repo{Owner: "acme", Name: fmt.Sprintf("a-rather-long-service-name-%02d", i)})
	}
	p := &pagedSearch{total: func(string) int { return 0 }, repoOf: func(int) string { return "" }}
	s.setGraphQL(p.serve)
	if _, err := s.client(t).PromoteSearch(context.Background(), PromoteQuery{Kind: "open", Repos: repos, Base: "stage", Open: true}); err != nil {
		t.Fatal(err)
	}
	if p.calls < 2 {
		t.Fatalf("%d searches for %d long names", p.calls, len(repos))
	}
	seen := 0
	for _, q := range p.asked {
		if len(q) >= 256 {
			t.Errorf("search of %d characters: %q", len(q), q)
		}
		seen += strings.Count(q, "repo:")
		if !strings.HasSuffix(q, "is:pr is:open base:stage sort:updated-desc") {
			t.Errorf("search %q", q)
		}
	}
	if seen != len(repos) {
		t.Errorf("%d repo qualifiers across the searches, want %d", seen, len(repos))
	}
}
