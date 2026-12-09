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
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,
			"r0":{"viewerPermission":"WRITE","issues":{"totalCount":0,"nodes":[]},
				"pullRequests":{"totalCount":2,"nodes":[`+asked+`,`+listPR(8, "not asked")+`]}}}}`)
	})
	out, err := s.client(t).ListOpen(context.Background(), []model.Repo{infra})
	if err != nil {
		t.Fatal(err)
	}
	r := out[infra]
	if r.Err != nil || len(r.PRs) != 2 {
		t.Fatalf("infra: %+v", r)
	}
	if got := r.PRs[0].ReviewRequests.TotalCount; got != 2 {
		t.Errorf("#7 has 2 requests pending, read %d", got)
	}
	if got := r.PRs[1].ReviewRequests.TotalCount; got != 0 {
		t.Errorf("#8 has none, read %d", got)
	}
}
