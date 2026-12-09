package ghapi

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestAPartlyAnsweredPRIsNotRead: a nulled file, or an error under the
// PR's alias, leaves the PR out rather than a list missing a path.
func TestAPartlyAnsweredPRIsNotRead(t *testing.T) {
	s := newServer(t)
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,"p0":{`+
			`"q0":{"headRefOid":"aaa","baseRefName":"main","files":{"totalCount":2,"nodes":[{"path":"notes/a.md","changeType":"MODIFIED"},null]}},`+
			`"q1":{"headRefOid":"bbb","baseRefName":"main","files":{"totalCount":1,"nodes":[{"path":"notes/b.md","changeType":"MODIFIED"}]}},`+
			`"q2":{"headRefOid":"ccc","baseRefName":"main","files":{"totalCount":1,"nodes":[{"path":"","changeType":"MODIFIED"}]}}`+
			`}},"errors":[{"message":"timeout","path":["p0","q0","files","nodes",1,"path"]},{"message":"x","path":["p0","q1","files"]}]}`)
	})
	got, err := s.client(t).ChangedPaths(context.Background(), model.Repo{Owner: "acme", Name: "infra"}, []int{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("no PR read in part is read: %+v", got)
	}
}

func TestBranchRulesSeesReviewersByPath(t *testing.T) {
	s := newServer(t)
	s.jsonOK("GET", "/repos/acme/infra/rules/branches/main", `[{"type":"pull_request","parameters":{"required_approving_review_count":0,"require_code_owner_review":true,"required_reviewers":[{"file_patterns":["infra/**"],"minimum_approvals":1,"reviewer":{"id":1,"type":"Team"}}]}}]`)
	r, err := s.client(t).BranchRules(context.Background(), model.Repo{Owner: "acme", Name: "infra"}, "main")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Known || !r.CodeOwner || !r.ReviewersByPath {
		t.Errorf("rules %+v", r)
	}
}
