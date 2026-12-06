package ghapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// basicPR is a release PR as relBasicQuery returns it.
func basicPR(n int, state string) string {
	return fmt.Sprintf(`{"number":%d,"title":"Release %d","body":"gate","isDraft":false,"state":%q,
		"updatedAt":"2026-10-21T10:00:00Z","createdAt":"2026-10-20T10:00:00Z","mergedAt":null,"headRefName":"release/2026-10-21",
		"headRefOid":"h%d","baseRefName":"main","mergeCommit":null,"author":{"login":"bob"},"labels":{"nodes":[]}}`, n, n, state, n)
}

// GitHub nulls a PR's whole node when one of its fields fails, with an
// error naming the path. The number list at the same place names the
// PR, and one more request reads it by its plain fields: it lists,
// marked ReadInPart with GitHub's error. A PR GitHub still won't answer
// for is counted by number; one whose number did not come back either
// is counted without. An error under a nullable child (one check the
// token cannot read) nulls only that child and costs no second request.
func TestReleasePRsReadsANulledPRAgain(t *testing.T) {
	s := newServer(t)
	var second atomic.Int32
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.Query, "p0: pullRequest(number: $n0)") {
			second.Add(1)
			if req.Variables["n0"] != float64(1002) || req.Variables["n1"] != float64(1004) || req.Variables["n2"] != float64(990) {
				t.Errorf("reads again the nulled PRs by number, in order: %v", req.Variables)
			}
			io.WriteString(w, `{"data":{"r0":{"p0":`+basicPR(1002, "OPEN")+`,"p1":null,"p2":`+basicPR(990, "MERGED")+`}},
				"errors":[{"type":"SERVICE_UNAVAILABLE","path":["r0","p1","headRefOid"],"message":"Something went wrong"}]}`)
			return
		}
		if !strings.Contains(req.Query, "openNums: pullRequests(states: [OPEN]") || !strings.Contains(req.Query, "mergedNums: pullRequests(states: [MERGED]") {
			t.Errorf("the release query lists the numbers beside the nodes: %s", req.Query)
		}
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,"r0":{"nameWithOwner":"acme/web-portal","isArchived":false,
			"prod":{"target":{"oid":"m"}},"stage":null,
			"open":{"totalCount":5,"nodes":[`+listPR(1001, "Release one")+`,null,`+listPR(1003, "Release three")+`,null,null]},
			"merged":{"nodes":[null]},
			"openNums":{"nodes":[{"number":1001},{"number":1002},{"number":1003},{"number":1004},null]},
			"mergedNums":{"nodes":[{"number":990}]}}},
			"errors":[
			  {"type":"FORBIDDEN","path":["r0","open","nodes",0,"commits","nodes",0,"commit","statusCheckRollup","contexts","nodes",0],"message":"Resource not accessible by personal access token"},
			  {"type":"SERVICE_UNAVAILABLE","path":["r0","open","nodes",1,"mergeStateStatus"],"message":"Timeout on mergeStateStatus"},
			  {"type":"SERVICE_UNAVAILABLE","path":["r0","open","nodes",3,"mergeable"],"message":"Timeout on mergeable"},
			  {"type":"SERVICE_UNAVAILABLE","path":["r0","open","nodes",4,"mergeable"],"message":"Timeout four"},
			  {"type":"SERVICE_UNAVAILABLE","path":["r0","merged","nodes",0,"commits"],"message":"Timeout merged"}]}`)
	})
	out, err := s.client(t).ReleasePRs(context.Background(), []model.Repo{portal}, "main", "stage")
	if err != nil {
		t.Fatal(err)
	}
	r := out[portal]
	if r.Err != nil {
		t.Fatalf("a partial answer is not a failed repo: %v", r.Err)
	}
	if second.Load() != 1 {
		t.Errorf("one second request for the nulled PRs: %d", second.Load())
	}
	byNum := map[int]*model.PR{}
	for _, p := range r.PRs {
		byNum[p.Number] = p
	}
	if len(r.PRs) != 4 || byNum[1001] == nil || byNum[1002] == nil || byNum[1003] == nil || byNum[990] == nil {
		t.Fatalf("every PR GitHub answered for lists: %+v", r.PRs)
	}
	if byNum[1001].ReadInPart != "" || byNum[1003].ReadInPart != "" {
		t.Error("an error under a nullable child marks nothing")
	}
	if p := byNum[1002]; p.ReadInPart != "Timeout on mergeStateStatus" || p.Repo != portal || p.HeadRefOid != "h1002" || p.Body != "gate" {
		t.Errorf("the nulled PR lists from its plain fields, marked with its own error: %+v", p)
	}
	if p := byNum[990]; p.ReadInPart != "Timeout merged" || p.State != "MERGED" {
		t.Errorf("a nulled merged PR too: %+v", p)
	}
	if len(r.Unreadable) != 2 || r.Unreadable[0].Number != 0 || r.Unreadable[0].Why != "Timeout four" ||
		r.Unreadable[1].Number != 1004 || r.Unreadable[1].Why != "Timeout on mergeable" || r.Unlisted != 0 {
		t.Errorf("not read at all: counted, by number where known: %+v (unlisted %d)", r.Unreadable, r.Unlisted)
	}
}

// Without a null node there is no second request, whatever errors sit
// under nullable children.
func TestReleasePRsNoSecondReadWithoutANull(t *testing.T) {
	s := newServer(t)
	var calls atomic.Int32
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,"r0":{"nameWithOwner":"acme/web-portal","isArchived":false,
			"prod":null,"stage":null,"open":{"totalCount":1,"nodes":[`+listPR(1001, "Release one")+`]},"merged":{"nodes":[]},
			"openNums":{"nodes":[{"number":1001}]},"mergedNums":{"nodes":[]}}},
			"errors":[{"type":"FORBIDDEN","path":["r0","open","nodes",0,"commits","nodes",0,"commit","statusCheckRollup","contexts","nodes",0],"message":"Resource not accessible"}]}`)
	})
	out, err := s.client(t).ReleasePRs(context.Background(), []model.Repo{portal}, "main", "stage")
	if err != nil || calls.Load() != 1 || len(out[portal].PRs) != 1 || len(out[portal].Unreadable) != 0 {
		t.Errorf("one request, one PR, nothing unread: %d %+v %v", calls.Load(), out[portal], err)
	}
}

// A PR's detail nulled by one failing field says GitHub would not read
// it, with GitHub's error, not that it is no pull request.
func TestPRDetailNulledByAFieldSaysSo(t *testing.T) {
	s := newServer(t)
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{"repository":{"pullRequest":null}},
			"errors":[{"type":"SERVICE_UNAVAILABLE","path":["repository","pullRequest","mergeStateStatus"],"message":"Timeout on mergeStateStatus"}]}`)
	})
	_, err := s.client(t).PRDetail(context.Background(), portal, 91)
	e, ok := AsError(err)
	if !ok || e.NotFound || !strings.Contains(e.Message, "GitHub would not read #91 in acme/web-portal: Timeout on mergeStateStatus") {
		t.Errorf("the error: %#v", err)
	}
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{"repository":{"pullRequest":null}},"errors":[{"type":"NOT_FOUND","path":["repository","pullRequest"],"message":"Could not resolve to a PullRequest with the number of 91."}]}`)
	})
	_, err = s.client(t).PRDetail(context.Background(), portal, 91)
	if e, ok := AsError(err); !ok || !e.NotFound {
		t.Errorf("a number that is no PR is still not found: %#v", err)
	}
}

// When the number at a null's place names a PR listed already (the two
// lists' order moved between them), the null is counted, unnamed.
func TestReleasePRsCountsANullWhoseNumberIsTaken(t *testing.T) {
	s := newServer(t)
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,"r0":{"nameWithOwner":"acme/web-portal","isArchived":false,
			"prod":null,"stage":null,"open":{"totalCount":2,"nodes":[`+listPR(1001, "Release one")+`,null]},"merged":{"nodes":[]},
			"openNums":{"nodes":[{"number":1002},{"number":1001}]},"mergedNums":{"nodes":[]}}},
			"errors":[{"type":"SERVICE_UNAVAILABLE","path":["r0","open","nodes",1,"mergeable"],"message":"Timeout"}]}`)
	})
	out, err := s.client(t).ReleasePRs(context.Background(), []model.Repo{portal}, "main", "stage")
	if r := out[portal]; err != nil || len(r.PRs) != 1 || len(r.Unreadable) != 1 || r.Unreadable[0].Number != 0 || r.Unreadable[0].Why != "Timeout" {
		t.Errorf("counted, unnamed: %+v %v", out[portal], err)
	}
}
