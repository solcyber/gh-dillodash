package ghapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestTraceKeepsFailedGraphQL: a GraphQL rate limit (a 200 whose body is
// only a RATE_LIMITED error) and a 502 each leave a trace line marked as
// failed, and count as GraphQL errors, not answers.
func TestTraceKeepsFailedGraphQL(t *testing.T) {
	s := newServer(t)
	n := 0
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		n++
		if n == 1 {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded for o/r"}]}`)
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	})
	u := NewUsage()
	var trace bytes.Buffer
	u.SetTrace(&trace)
	c := s.client(t)
	c.usage = u
	ctx := WithSource(context.Background(), "detail")
	for range 2 {
		if _, _, _, err := c.PRHead(ctx, model.Repo{Owner: "o", Name: "r"}, 7); err == nil {
			t.Fatal("want an error")
		}
	}
	lines := strings.Split(strings.TrimSpace(trace.String()), "\n")
	var gql []traceLine
	for _, l := range lines {
		var tl traceLine
		_ = json.Unmarshal([]byte(l), &tl)
		if strings.HasPrefix(tl.Path, "graphql ") {
			gql = append(gql, tl)
		}
	}
	if len(gql) < 2 || gql[0].Error != "rate limited" || gql[0].Status != 200 || gql[len(gql)-1].Error == "" {
		t.Fatalf("graphql trace lines = %+v\n%s", gql, trace.String())
	}
	if strings.Contains(trace.String(), "o/r") {
		t.Errorf("the trace names the repo:\n%s", trace.String())
	}
	if got := u.Snapshot().By["detail"]; got.GQL != 0 || got.GQLErr < 2 {
		t.Errorf("counts = %+v, want no answers and the errors counted", got)
	}
}
