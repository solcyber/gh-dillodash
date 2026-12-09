package ghapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestListAndDetailReadReviewRequests: a pending review request says a
// review is owed, so both the list row and the detail read it.
func TestListAndDetailReadReviewRequests(t *testing.T) {
	for name, q := range map[string]string{"list": listPRFragment, "detail": prDetailQuery} {
		if !strings.Contains(q, "reviewRequests { totalCount }") {
			t.Errorf("the %s query does not read review requests", name)
		}
	}
}

func TestListParsesReviewRequests(t *testing.T) {
	s := newServer(t)
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		w.Header().Set("Content-Type", "application/json")
		asked := strings.Replace(listPR(7, "asked"), `"additions":1`, `"reviewRequests":{"totalCount":2},"additions":1`, 1)
		none := strings.Replace(listPR(8, "not asked"), `"additions":1`, `"reviewRequests":{"totalCount":0},"additions":1`, 1)
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,
			"r0":{"viewerPermission":"WRITE","issues":{"totalCount":0,"nodes":[]},
				"pullRequests":{"totalCount":3,"nodes":[`+asked+`,`+none+`,`+listPR(9, "unread")+`]}}}}`)
	})
	out, err := s.client(t).ListOpen(context.Background(), []model.Repo{infra})
	if err != nil {
		t.Fatal(err)
	}
	r := out[infra]
	if r.Err != nil || len(r.PRs) != 3 {
		t.Fatalf("infra: %+v", r)
	}
	if got := r.PRs[0].ReviewRequests; got == nil || got.TotalCount != 2 {
		t.Errorf("#7 has 2 requests pending, read %+v", got)
	}
	if got := r.PRs[1].ReviewRequests; got == nil || got.TotalCount != 0 {
		t.Errorf("#8 has none, read %+v", got)
	}
	if got := r.PRs[2].ReviewRequests; got != nil {
		t.Errorf("#9's requests were not in the answer, so they are unread (nil), not none: %+v", got)
	}
}
