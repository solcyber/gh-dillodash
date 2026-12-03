package ghapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestFindNumberIsOneRequest: where #n is, across repos, is one aliased
// issueOrPullRequest query: a PR, an issue, nothing, and a repo the token
// cannot see (left out).
func TestFindNumberIsOneRequest(t *testing.T) {
	etl := model.Repo{Owner: "acme", Name: "etl-jobs"}
	ghost := model.Repo{Owner: "acme", Name: "ghost"}
	s := newServer(t)
	calls := 0
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if req.Variables["num"] != float64(12) || !strings.Contains(req.Query, "$num: Int!") ||
			!strings.Contains(req.Query, "r3: repository(owner: $o3, name: $n3) { issueOrPullRequest(number: $num) { __typename } }") {
			t.Errorf("find request: %s %v", req.Query, req.Variables)
		}
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,
			"r0":{"issueOrPullRequest":{"__typename":"PullRequest"}},
			"r1":{"issueOrPullRequest":{"__typename":"Issue"}},
			"r2":{"issueOrPullRequest":null},
			"r3":null},
			"errors":[{"type":"NOT_FOUND","path":["r2","issueOrPullRequest"],"message":"Could not resolve to an issue or pull request with the number of 12."},
			          {"type":"NOT_FOUND","path":["r3"],"message":"Could not resolve to a Repository with the name 'acme/ghost'."}]}`)
	})
	out, err := s.client(t).FindNumber(context.Background(), []model.Repo{infra, portal, etl, ghost}, 12)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || out[infra] != FoundPR || out[portal] != FoundIssue {
		t.Errorf("calls=%d out=%v", calls, out)
	}
	if k, ok := out[etl]; !ok || k != "" {
		t.Errorf("no #12 in etl-jobs: %q %v", k, ok)
	}
	if _, ok := out[ghost]; ok {
		t.Error("a repo the token cannot see is left out")
	}
}
