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

// splitServer answers the three list requests of one heavy repo: the
// whole-repo request (r0) as whole says, the light list (l0) with the
// PRs numbered 1..open, and each rows request (p0) as rows says, or
// with every PR it asked for when rows is nil.
type splitServer struct {
	*server
	mu    sync.Mutex
	open  int
	seen  []string // "r0", "l0", "p0:<numbers asked>"
	whole func(w http.ResponseWriter)
	rows  func(w http.ResponseWriter, nums []int) bool // true: answered
}

func newSplitServer(t *testing.T, open int) *splitServer {
	t.Helper()
	ss := &splitServer{server: newServer(t), open: open}
	ss.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(req.Query, "l0: repository"):
			ss.note("l0")
			nodes := make([]string, ss.open)
			for i := range nodes {
				nodes[i] = fmt.Sprintf(`{"number":%d}`, i+1)
			}
			fmt.Fprintf(w, `{"data":{%s,"l0":{"viewerPermission":"WRITE","issues":{"totalCount":1,"nodes":[{"number":900,"title":"an issue"}]},
				"pullRequests":{"totalCount":%d,"nodes":[%s]}}}}`, rateLimitJSON(), ss.open, strings.Join(nodes, ","))
		case strings.Contains(req.Query, "p0: repository"):
			nums := rowNums(req)
			ss.note("p0:" + fmt.Sprint(nums))
			ss.mu.Lock()
			rows := ss.rows
			ss.mu.Unlock()
			if rows != nil && rows(w, nums) {
				return
			}
			io.WriteString(w, rowsJSON(nums, nil))
		default:
			ss.note("r0")
			ss.mu.Lock()
			whole := ss.whole
			ss.mu.Unlock()
			whole(w)
		}
	})
	return ss
}

func (ss *splitServer) note(s string) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.seen = append(ss.seen, s)
}

// requests returns what was asked since the last call, sorted (the rows
// requests run side by side).
func (ss *splitServer) requests() []string {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	out := ss.seen
	ss.seen = nil
	sort.Strings(out)
	return out
}

func count(reqs []string, prefix string) int {
	n := 0
	for _, r := range reqs {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

// rowNums is the PR numbers a rows request asked for, in alias order.
func rowNums(req gqlReq) []int {
	var nums []int
	for i := 0; ; i++ {
		v, ok := req.Variables[fmt.Sprintf("x%d", i)].(float64)
		if !ok {
			return nums
		}
		nums = append(nums, int(v))
	}
}

// rowsJSON answers a rows request; override replaces a PR's node by its
// number ("null", or a node with another state).
func rowsJSON(nums []int, override map[int]string) string {
	parts := make([]string, len(nums))
	for i, n := range nums {
		node, ok := override[n]
		if !ok {
			node = listPR(n, fmt.Sprintf("change %d", n))
		}
		parts[i] = fmt.Sprintf(`"q%d":%s`, i, node)
	}
	return `{"data":{` + rateLimitJSON() + `,"p0":{` + strings.Join(parts, ",") + `}}}`
}

func badGateway(w http.ResponseWriter) {
	w.WriteHeader(504)
	io.WriteString(w, `{"message":"Gateway Timeout"}`)
}

func wholeJSON(prs int) string {
	nodes := make([]string, prs)
	for i := range nodes {
		nodes[i] = listPR(i+1, "whole")
	}
	return fmt.Sprintf(`{"data":{%s,"r0":{"viewerPermission":"WRITE","issues":{"totalCount":0,"nodes":[]},
		"pullRequests":{"totalCount":%d,"nodes":[%s]}}}}`, rateLimitJSON(), prs, strings.Join(nodes, ","))
}

func TestListOpenReadsAHeavyRepoInParts(t *testing.T) {
	ss := newSplitServer(t, 23)
	ss.whole = badGateway
	c := ss.client(t)
	out, err := c.ListOpen(context.Background(), []model.Repo{infra})
	if err != nil {
		t.Fatalf("a repo too heavy for one request still loads: %v", err)
	}
	r := out[infra]
	if r.Err != nil || len(r.PRs) != 23 || len(r.Issues) != 1 || r.Permission != "WRITE" || len(r.Notes) != 0 {
		t.Fatalf("the split read: err %v, %d PRs, %d issues, %q, notes %q", r.Err, len(r.PRs), len(r.Issues), r.Permission, r.Notes)
	}
	for i, p := range r.PRs {
		if p.Number != i+1 || p.Repo != infra {
			t.Fatalf("rows keep the list's order and carry the repo: #%d at %d (%v)", p.Number, i, p.Repo)
		}
	}
	if cl, ok := model.ClusterCI(r.PRs[22]); !ok || cl.Glyphs != "+." {
		t.Errorf("a row carries its check rollup: %+v %v", cl, ok)
	}
	reqs := ss.requests()
	if count(reqs, "r0") != 1 || count(reqs, "l0") != 1 || count(reqs, "p0") != 3 {
		t.Errorf("one failed whole read, one light list, 23 rows in three requests: %v", reqs)
	}

	// from then on the repo goes straight to the split read
	if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	if reqs = ss.requests(); count(reqs, "r0") != 0 || count(reqs, "l0") != 1 || count(reqs, "p0") != 3 {
		t.Errorf("a heavy repo is not asked whole again: %v", reqs)
	}

	// until its open PRs are few: that read is still split, the next whole
	ss.open = 4
	ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeJSON(4)) }
	if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	ss.requests()
	if out, err = c.ListOpen(context.Background(), []model.Repo{infra}); err != nil || len(out[infra].PRs) != 4 {
		t.Fatalf("whole again: %v, %d PRs", err, len(out[infra].PRs))
	}
	if reqs = ss.requests(); len(reqs) != 1 || reqs[0] != "r0" {
		t.Errorf("a repo with few open PRs is one request again: %v", reqs)
	}
}

func TestListOpenASlowAnswerSplitsTheNextRead(t *testing.T) {
	var svc serviceClock
	ss := newSplitServer(t, 12)
	ss.whole = func(w http.ResponseWriter) {
		svc.take(80 * time.Millisecond)
		io.WriteString(w, wholeJSON(12))
	}
	c := ss.client(t)
	svc.on(c)
	c.slowAfter = 20 * time.Millisecond
	out, err := c.ListOpen(context.Background(), []model.Repo{infra})
	if err != nil || len(out[infra].PRs) != 12 {
		t.Fatalf("the slow answer is still the answer: %v, %d PRs", err, len(out[infra].PRs))
	}
	if reqs := ss.requests(); len(reqs) != 1 {
		t.Fatalf("nothing is read twice: %v", reqs)
	}
	if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	if reqs := ss.requests(); count(reqs, "r0") != 0 || count(reqs, "l0") != 1 || count(reqs, "p0") != 2 {
		t.Errorf("an answer past half the timeout sends the next read in parts: %v", reqs)
	}

	// slow with few PRs is GitHub's day, not the repo's weight
	few := newSplitServer(t, 3)
	few.whole = func(w http.ResponseWriter) {
		svc.take(80 * time.Millisecond)
		io.WriteString(w, wholeJSON(3))
	}
	c = few.client(t)
	svc.on(c)
	c.slowAfter = 20 * time.Millisecond
	for range 2 {
		if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
			t.Fatal(err)
		}
	}
	if reqs := few.requests(); len(reqs) != 2 || count(reqs, "r0") != 2 {
		t.Errorf("a slow repo with few open PRs stays whole: %v", reqs)
	}
}

func TestListRowsHalveOnATimeout(t *testing.T) {
	ss := newSplitServer(t, 10)
	ss.whole = badGateway
	ss.rows = func(w http.ResponseWriter, nums []int) bool {
		if len(nums) == 10 { // the full chunk is too much; its halves are not
			badGateway(w)
			return true
		}
		return false
	}
	out, err := ss.client(t).ListOpen(context.Background(), []model.Repo{infra})
	if err != nil || out[infra].Err != nil || len(out[infra].PRs) != 10 || len(out[infra].Notes) != 0 {
		t.Fatalf("a rows request that fails is read as two halves: %v / %+v", err, out[infra])
	}
	for i, p := range out[infra].PRs {
		if p.Number != i+1 {
			t.Fatalf("the halves keep the order: #%d at %d", p.Number, i)
		}
	}
	reqs := ss.requests()
	if count(reqs, "p0") != 3 || count(reqs, "p0:[1 2 3 4 5]") != 1 || count(reqs, "p0:[6 7 8 9 10]") != 1 {
		t.Errorf("one full request, then two halves, and no third try: %v", reqs)
	}
}

func TestListSplitSaysWhatItCouldNotRead(t *testing.T) {
	ss := newSplitServer(t, 25)
	ss.whole = badGateway
	ss.rows = func(w http.ResponseWriter, nums []int) bool {
		switch {
		case nums[0] > 10 && nums[0] <= 20: // the second chunk and both its halves
			badGateway(w)
		case nums[0] == 21: // GitHub answers for four of the last five
			io.WriteString(w, rowsJSON(nums, map[int]string{23: "null"}))
		default:
			return false
		}
		return true
	}
	c := ss.client(t)
	out, err := c.ListOpen(context.Background(), []model.Repo{infra})
	if err != nil || out[infra].Err != nil {
		t.Fatalf("part of a repo is not an error: %v / %v", err, out[infra].Err)
	}
	r := out[infra]
	if len(r.PRs) != 14 {
		t.Errorf("the PRs that were read are listed: %d", len(r.PRs))
	}
	if len(r.Notes) != 1 || r.Notes[0] != "couldn't read 11 of 25 open PRs — r retries" {
		t.Errorf("and the rest are counted, never dropped in silence: %q", r.Notes)
	}

	// nothing read at all is the repo's error, and the call's when it
	// was the only repo
	ss.rows = func(w http.ResponseWriter, nums []int) bool { badGateway(w); return true }
	out, err = c.ListOpen(context.Background(), []model.Repo{infra})
	if err == nil || !strings.Contains(err.Error(), "504") || out[infra].Err == nil {
		t.Errorf("no row read: %v / %v", err, out[infra].Err)
	}
}

func TestListSplitDropsAPRThatClosed(t *testing.T) {
	ss := newSplitServer(t, 11)
	ss.whole = badGateway
	ss.rows = func(w http.ResponseWriter, nums []int) bool {
		merged := strings.Replace(listPR(4, "merged since"), `{"number"`, `{"state":"MERGED","number"`, 1)
		open := strings.Replace(listPR(5, "open"), `{"number"`, `{"state":"OPEN","number"`, 1)
		io.WriteString(w, rowsJSON(nums, map[int]string{4: merged, 5: open}))
		return true
	}
	out, err := ss.client(t).ListOpen(context.Background(), []model.Repo{infra})
	if err != nil || len(out[infra].PRs) != 10 || len(out[infra].Notes) != 0 {
		t.Fatalf("a PR merged between the two reads leaves the list without a note: %v, %d PRs, %q", err, len(out[infra].PRs), out[infra].Notes)
	}
	for _, p := range out[infra].PRs {
		if p.Number == 4 {
			t.Error("the merged PR is still listed")
		}
	}
}

func TestListSplitRateLimitFailsTheCall(t *testing.T) {
	ss := newSplitServer(t, 30)
	ss.whole = badGateway
	ss.rows = func(w http.ResponseWriter, nums []int) bool {
		if nums[0] != 11 {
			return false
		}
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(403)
		io.WriteString(w, `{"message":"You have exceeded a secondary rate limit"}`)
		return true
	}
	_, err := ss.client(t).ListOpen(context.Background(), []model.Repo{infra, portal})
	if !IsRateLimit(err) {
		t.Fatalf("a rate limit inside the split read backs the refresh off: %v", err)
	}
	// two repos share the failed chunk, and each asks for its rows once
	if reqs := ss.requests(); count(reqs, "p0:[11 ") != 2 || count(reqs, "p0") != 6 {
		t.Errorf("a rate-limited request is not tried again in halves: %v", reqs)
	}
}

func TestListOpenPRListErrorIsANote(t *testing.T) {
	s := newServer(t)
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,
			"r0":{"issues":{"totalCount":0,"nodes":[]},"pullRequests":null},
			"r1":{"issues":{"totalCount":0,"nodes":[]},"pullRequests":{"totalCount":1,"nodes":[`+listPR(7, "hidden checks")+`]}}},
			"errors":[{"path":["r0","pullRequests"],"message":"Something went wrong while executing your query."},
			          {"type":"FORBIDDEN","path":["r1","pullRequests","nodes",0,"commits","nodes",0,"commit","statusCheckRollup","contexts","nodes",0],"message":"Resource not accessible by personal access token"}]}`)
	})
	out, err := s.client(t).ListOpen(context.Background(), []model.Repo{infra, portal})
	if err != nil {
		t.Fatal(err)
	}
	if n := out[infra].Notes; len(n) != 1 || n[0] != "open PRs not read (Something went wrong while executing your query.)" {
		t.Errorf("no PR list is \"not read\", never \"none open\": %q", n)
	}
	if r := out[portal]; len(r.PRs) != 1 || len(r.Notes) != 0 {
		t.Errorf("an error inside a PR (a token's hidden checks) is no note: %+v", r)
	}
}

func TestSplitQueryShapes(t *testing.T) {
	l := lightListQuery()
	for _, want := range []string{"$o0: String!, $n0: String!", "l0: repository(owner: $o0, name: $n0)", "viewerPermission",
		"issues(states: OPEN, first: 100", "pullRequests(states: OPEN, last: 100", "nodes { number }", "rateLimit { limit remaining resetAt cost }"} {
		if !strings.Contains(l, want) {
			t.Errorf("light list query lacks %q", want)
		}
	}
	for _, not := range []string{"statusCheckRollup", "ListPR", "latestReviews"} {
		if strings.Contains(l, not) {
			t.Errorf("the light list reads no row: it has %q", not)
		}
	}
	q := listRowsQuery(2)
	for _, want := range []string{"$owner: String!, $name: String!, $x0: Int!, $x1: Int!", "p0: repository(owner: $owner, name: $name)",
		"q1: pullRequest(number: $x1) { state ...ListPR }", "fragment ListPR on PullRequest", "statusCheckRollup"} {
		if !strings.Contains(q, want) {
			t.Errorf("rows query lacks %q", want)
		}
	}
	if strings.Contains(q, "$x2") || strings.Contains(q, "$n0") {
		t.Error("rows query has an extra variable")
	}
	// a trace tells the three requests apart
	if QueryClass(l) != "l0" || QueryClass(q) != "p0" || QueryClass(listQuery(1)) != "r0" {
		t.Errorf("trace labels: %q %q %q", QueryClass(l), QueryClass(q), QueryClass(listQuery(1)))
	}
	if strings.Count(withCost(l), "rateLimit") != 1 || strings.Count(withCost(q), "rateLimit") != 1 {
		t.Error("both read the rate limit once")
	}
}
