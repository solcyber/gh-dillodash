package ghapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// TestIssueBodiesWithLabelReadsNoComments: the bodies-only read asks for
// the issues without their comments; IssuesWithLabel (the window
// manifests read their comments) still asks for them.
func TestIssueBodiesWithLabelReadsNoComments(t *testing.T) {
	s := newServer(t)
	var mu sync.Mutex
	var queries []string
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		mu.Lock()
		queries = append(queries, req.Query)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,"repository":{"issues":{"totalCount":1,"nodes":[
			{"number":31,"title":"Release leases","body":"lease block","state":"OPEN","author":{"login":"alice"}}]}}}}`)
	})
	c := s.client(t)
	issues, err := c.IssueBodiesWithLabel(context.Background(), infra, "release-lease", 5)
	if err != nil || len(issues) != 1 || issues[0].Body != "lease block" || issues[0].Repo != infra {
		t.Fatalf("IssueBodiesWithLabel: %+v %v", issues, err)
	}
	if _, err := c.IssuesWithLabel(context.Background(), infra, "window-manifest", 10); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 2 {
		t.Fatalf("%d queries", len(queries))
	}
	if strings.Contains(queries[0], "comments(") || !strings.Contains(queries[0], "body") {
		t.Errorf("the bodies-only read asks for comments:\n%s", queries[0])
	}
	if !strings.Contains(queries[1], "comments(last: 100)") {
		t.Errorf("IssuesWithLabel lost its comments:\n%s", queries[1])
	}
}
