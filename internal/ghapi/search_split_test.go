package ghapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// searchServer answers the three requests of a heavy set of searches:
// the whole read (s0) as whole says, the light read (t0) with hits in
// its first search, and each rows request (h0) as rows says, or with
// every PR it asked for when rows is nil. A hit's id is "PR_<number>".
type searchServer struct {
	*server
	mu    sync.Mutex
	hits  []searchHit
	seen  []string // "s0", "t0", "h0:<ids asked>"
	whole func(w http.ResponseWriter)
	rows  func(w http.ResponseWriter, ids []string) bool // true: answered
}

type searchHit struct {
	n    int
	repo string
}

func newSearchServer(t *testing.T, hits []searchHit) *searchServer {
	t.Helper()
	ss := &searchServer{server: newServer(t), hits: hits}
	ss.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		ss.mu.Lock()
		hits, whole, rows := ss.hits, ss.whole, ss.rows
		ss.mu.Unlock()
		switch {
		case strings.Contains(req.Query, "t0: search"):
			ss.note("t0")
			nodes := make([]string, len(hits))
			for i, h := range hits {
				nodes[i] = fmt.Sprintf(`{"id":"PR_%d","number":%d,"repository":{"nameWithOwner":%q}}`, h.n, h.n, h.repo)
			}
			fmt.Fprintf(w, `{"data":{%s,"t0":{"issueCount":%d,"nodes":[%s]},"t1":{"issueCount":0,"nodes":[]},"t2":{"issueCount":0,"nodes":[]}}}`,
				rateLimitJSON(), len(hits), strings.Join(nodes, ","))
		case strings.Contains(req.Query, "h0: nodes"):
			var ids []string
			for _, v := range req.Variables["ids"].([]any) {
				ids = append(ids, v.(string))
			}
			ss.note("h0:" + strings.Join(ids, " "))
			if rows != nil && rows(w, ids) {
				return
			}
			io.WriteString(w, searchRowsJSON(ids, nil))
		default:
			ss.note("s0")
			whole(w)
		}
	})
	return ss
}

func (ss *searchServer) note(s string) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.seen = append(ss.seen, s)
}

func (ss *searchServer) requests() []string {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	out := ss.seen
	ss.seen = nil
	sort.Strings(out)
	return out
}

func (ss *searchServer) set(f func()) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	f()
}

// searchRowsJSON answers a rows request in the order asked; override
// replaces a PR's node by its id.
func searchRowsJSON(ids []string, override map[string]string) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		node, ok := override[id]
		if !ok {
			var n int
			fmt.Sscanf(id, "PR_%d", &n)
			node = listPR(n, "a change")
		}
		parts[i] = node
	}
	return `{"data":{` + rateLimitJSON() + `,"h0":[` + strings.Join(parts, ",") + `]}}`
}

func hitsIn(repo string, from, to int) []searchHit {
	var out []searchHit
	for n := from; n <= to; n++ {
		out = append(out, searchHit{n, repo})
	}
	return out
}

// wholeSearchJSON is the one-request answer for hits.
func wholeSearchJSON(hits []searchHit) string {
	nodes := make([]string, len(hits))
	for i, h := range hits {
		p := listPR(h.n, "a change")
		nodes[i] = p[:len(p)-1] + `,"repository":{"nameWithOwner":"` + h.repo + `"}}`
	}
	return fmt.Sprintf(`{"data":{%s,"s0":{"issueCount":%d,"nodes":[%s]},"s1":{"issueCount":0,"nodes":[]},"s2":{"issueCount":0,"nodes":[]}}}`,
		rateLimitJSON(), len(hits), strings.Join(nodes, ","))
}

func TestSearchesTooHeavyAreReadInParts(t *testing.T) {
	// thirty PRs of a repo the list already reads, twelve of another
	hits := append(hitsIn("acme/infra", 1, 30), hitsIn("acme/billing", 101, 112)...)
	ss := newSearchServer(t, hits)
	ss.whole = badGateway
	c := ss.client(t)
	out, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, []model.Repo{infra})
	if err != nil || out.Partial || len(out.Notes) != 0 {
		t.Fatalf("searches too heavy for one request still answer: %v / %+v", err, out)
	}
	if len(out.PRs) != 12 {
		t.Fatalf("the PRs outside the skipped repo: %d", len(out.PRs))
	}
	for i, p := range out.PRs {
		if p.Number != 101+i || p.Repo.String() != "acme/billing" {
			t.Fatalf("rows keep the search's order and carry the repo: %s#%d at %d", p.Repo, p.Number, i)
		}
	}
	if cl, ok := model.ClusterCI(out.PRs[0]); !ok || cl.Glyphs != "+." {
		t.Errorf("a row carries its check rollup: %+v %v", cl, ok)
	}
	reqs := ss.requests()
	if count(reqs, "s0") != 1 || count(reqs, "t0") != 1 || count(reqs, "h0") != 2 {
		t.Errorf("one failed whole read, one light read, twelve rows in two requests: %v", reqs)
	}
	for _, r := range reqs {
		if strings.HasPrefix(r, "h0") && (strings.Contains(r, "PR_1 ") || strings.Contains(r, "PR_30")) {
			t.Errorf("a PR of a skipped repo costs no row: %s", r)
		}
	}

	// from then on these searches go straight to the split read
	if _, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	if reqs = ss.requests(); count(reqs, "s0") != 0 || count(reqs, "t0") != 1 {
		t.Errorf("heavy searches are not asked whole again: %v", reqs)
	}
	// other searches are not: the set is kept by what is searched
	ss.set(func() { ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeSearchJSON(nil)) } })
	if _, err := c.ListRequestedOrgs(context.Background(), []string{"other"}, nil); err != nil {
		t.Fatal(err)
	}
	if reqs = ss.requests(); len(reqs) != 1 || reqs[0] != "s0" {
		t.Errorf("another organization's searches are one request: %v", reqs)
	}

	// until they find few PRs: that read is still split, the next whole
	few := hitsIn("acme/billing", 101, 103)
	ss.set(func() {
		ss.hits = few
		ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeSearchJSON(few)) }
	})
	if _, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	ss.requests()
	if out, err = c.ListRequestedOrgs(context.Background(), []string{"acme"}, []model.Repo{infra}); err != nil || len(out.PRs) != 3 {
		t.Fatalf("whole again: %v, %d PRs", err, len(out.PRs))
	}
	if reqs = ss.requests(); len(reqs) != 1 || reqs[0] != "s0" {
		t.Errorf("searches that find few PRs are one request again: %v", reqs)
	}
}

func TestSearchesASlowAnswerSplitsTheNextRead(t *testing.T) {
	hits := hitsIn("acme/billing", 1, 12)
	var svc serviceClock
	ss := newSearchServer(t, hits)
	ss.whole = func(w http.ResponseWriter) {
		svc.take(80 * time.Millisecond)
		io.WriteString(w, wholeSearchJSON(hits))
	}
	c := ss.client(t)
	svc.on(c)
	c.slowAfter = 20 * time.Millisecond
	if out, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, nil); err != nil || len(out.PRs) != 12 {
		t.Fatalf("the slow answer is still the answer: %v, %d PRs", err, len(out.PRs))
	}
	if reqs := ss.requests(); len(reqs) != 1 {
		t.Fatalf("nothing is read twice: %v", reqs)
	}
	if _, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, nil); err != nil {
		t.Fatal(err)
	}
	if reqs := ss.requests(); count(reqs, "s0") != 0 || count(reqs, "t0") != 1 || count(reqs, "h0") != 2 {
		t.Errorf("an answer past half the timeout sends the next read in parts: %v", reqs)
	}
}

func TestSearchSplitSaysWhatItCouldNotRead(t *testing.T) {
	ss := newSearchServer(t, hitsIn("acme/billing", 1, 25))
	ss.whole = badGateway
	ss.rows = func(w http.ResponseWriter, ids []string) bool {
		switch {
		case len(ids) == 10 && ids[0] == "PR_1": // too much at ten, fine as two fives
			badGateway(w)
		case ids[0] == "PR_11" || ids[0] == "PR_16": // the second ten and both its halves
			badGateway(w)
		case ids[0] == "PR_21": // one of the last five merged since, one GitHub will not answer for
			merged := strings.Replace(listPR(22, "merged since"), `{"number"`, `{"state":"MERGED","number"`, 1)
			io.WriteString(w, searchRowsJSON(ids, map[string]string{"PR_22": merged, "PR_24": "null"}))
		default:
			return false
		}
		return true
	}
	c := ss.client(t)
	out, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, nil)
	if err != nil {
		t.Fatalf("part of the answer is not an error: %v", err)
	}
	if len(out.PRs) != 13 {
		t.Errorf("ten read as two halves and three of the last five: %d", len(out.PRs))
	}
	for _, p := range out.PRs {
		if p.Number == 22 {
			t.Error("a PR merged between the two reads is still listed")
		}
	}
	if !out.Partial || len(out.Notes) != 1 || out.Notes[0] != "requested orgs: couldn't read 11 of 25 PRs — r retries" {
		t.Errorf("the rest are counted, never dropped in silence: %v %q", out.Partial, out.Notes)
	}

	// no row read at all is the call's error
	ss.set(func() { ss.rows = func(w http.ResponseWriter, ids []string) bool { badGateway(w); return true } })
	if _, err = c.ListRequestedOrgs(context.Background(), []string{"acme"}, nil); err == nil || !strings.Contains(err.Error(), "504") {
		t.Errorf("no row read: %v", err)
	}
}

func TestSearchSplitRateLimitFailsTheCall(t *testing.T) {
	ss := newSearchServer(t, hitsIn("acme/billing", 1, 20))
	ss.whole = badGateway
	ss.rows = func(w http.ResponseWriter, ids []string) bool {
		if ids[0] != "PR_11" {
			return false
		}
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(403)
		io.WriteString(w, `{"message":"You have exceeded a secondary rate limit"}`)
		return true
	}
	_, err := ss.client(t).ListRequested(context.Background(), []model.Repo{{Owner: "acme", Name: "billing"}})
	if !IsRateLimit(err) {
		t.Fatalf("a rate limit inside the split read backs the refresh off: %v", err)
	}
	if reqs := ss.requests(); count(reqs, "h0:PR_11 ") != 1 || count(reqs, "h0") != 2 {
		t.Errorf("a rate-limited request is not tried again in halves: %v", reqs)
	}
}

func TestSearchSplitQueryShapes(t *testing.T) {
	l := requestedLightQuery(2)
	for _, want := range []string{"$q0: String!, $q1: String!", "t1: search(query: $q1, type: ISSUE, first: 50)", "issueCount",
		"nodes { ... on PullRequest { id number repository { nameWithOwner } } }", "rateLimit { limit remaining resetAt cost }"} {
		if !strings.Contains(l, want) {
			t.Errorf("light search query lacks %q", want)
		}
	}
	for _, not := range []string{"statusCheckRollup", "ListPR", "$q2"} {
		if strings.Contains(l, not) {
			t.Errorf("the light search reads no row: it has %q", not)
		}
	}
	for _, want := range []string{"$ids: [ID!]!", "h0: nodes(ids: $ids) { ... on PullRequest { state ...ListPR } }",
		"fragment ListPR on PullRequest", "statusCheckRollup"} {
		if !strings.Contains(requestedRowsQuery, want) {
			t.Errorf("search rows query lacks %q", want)
		}
	}
	// a trace tells the three requests apart
	if QueryClass(l) != "t0" || QueryClass(requestedRowsQuery) != "h0" || QueryClass(requestedQuery(1)) != "s0" {
		t.Errorf("trace labels: %q %q %q", QueryClass(l), QueryClass(requestedRowsQuery), QueryClass(requestedQuery(1)))
	}
}
