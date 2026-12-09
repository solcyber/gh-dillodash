package ghapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

func TestChangedPathsReadsInChunks(t *testing.T) {
	s := newServer(t)
	var queries []gqlReq
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		queries = append(queries, req)
		var parts []string
		for i := 0; ; i++ {
			n, ok := req.Variables[fmt.Sprintf("x%d", i)]
			if !ok {
				break
			}
			switch int(n.(float64)) {
			case 3:
				parts = append(parts, fmt.Sprintf(`"q%d":null`, i)) // not answered for
			case 4:
				parts = append(parts, fmt.Sprintf(`"q%d":{"headRefOid":"bbb","baseRefName":"main","files":{"totalCount":2,"nodes":[{"path":"a.md","changeType":"MODIFIED"},{"path":"b.md","changeType":"RENAMED"}]}}`, i))
			default:
				parts = append(parts, fmt.Sprintf(`"q%d":{"headRefOid":"aaa","baseRefName":"main","files":{"totalCount":1,"nodes":[{"path":"notes/x.md","changeType":"ADDED"}]}}`, i))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{`+rateLimitJSON()+`,"p0":{`+strings.Join(parts, ",")+`}}}`)
	})
	nums := make([]int, 0, 12)
	for n := 1; n <= 12; n++ {
		nums = append(nums, n)
	}
	got, err := s.client(t).ChangedPaths(context.Background(), model.Repo{Owner: "acme", Name: "infra"}, nums)
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 {
		t.Fatalf("12 PRs are two requests of at most %d, got %d", changedPathsChunk, len(queries))
	}
	if !strings.Contains(queries[0].Query, "baseRefName files(first: 100) { totalCount nodes { path changeType } }") || !strings.Contains(queries[0].Query, "$x9: Int!") || strings.Contains(queries[0].Query, "$x10") {
		t.Errorf("the first query reads ten PRs' files:\n%s", queries[0].Query)
	}
	if _, ok := got[3]; ok || len(got) != 11 {
		t.Errorf("a PR not answered for is absent: %d read, #3 %v", len(got), got[3])
	}
	if p := got[1]; p.Head != "aaa" || !p.Whole() || p.Paths[0] != "notes/x.md" {
		t.Errorf("#1 read whole: %+v", p)
	}
	if p := got[4]; !p.Renamed || p.Whole() {
		t.Errorf("a rename is never whole: %+v", p)
	}
}

func TestListAndDetailReadAutoMerge(t *testing.T) {
	for name, q := range map[string]string{"list": listPRFragment, "detail": prDetailQuery} {
		if !strings.Contains(q, "autoMergeRequest { enabledAt }") {
			t.Errorf("the %s query does not read auto-merge", name)
		}
	}
}
