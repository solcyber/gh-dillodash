package ghapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

var webRepo = model.Repo{Owner: "acme", Name: "web"}

func prNode(n int) string {
	return fmt.Sprintf(`{"number":%d,"title":"t%d","state":"MERGED","mergeCommit":{"oid":"m%d"},"author":{"login":"bob","__typename":"User"}}`, n, n, n)
}

// TestPromoteWrites: the commit goes through createCommitOnBranch with
// the expected head and base64 contents; a tag is a tag object, then its
// ref; a missing file is "no such file", not an error.
func TestPromoteWrites(t *testing.T) {
	s := newServer(t)
	var mutation gqlReq
	s.setGraphQL(func(w http.ResponseWriter, req gqlReq) {
		mutation = req
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":{"createCommitOnBranch":{"commit":{"oid":"newoid"}}}}`)
	})
	c := s.client(t)
	oid, err := c.CommitOnBranch(context.Background(), webRepo, "promote/1-stage", "head1", "Promote #1", "body",
		[]model.FileAdd{{Path: "a.sql", Base64: "QQ=="}}, []string{"old.txt"})
	if err != nil || oid != "newoid" {
		t.Fatalf("oid %q err %v", oid, err)
	}
	in, _ := json.Marshal(mutation.Variables["input"])
	for _, want := range []string{`"expectedHeadOid":"head1"`, `"branchName":"promote/1-stage"`, `"repositoryNameWithOwner":"acme/web"`,
		`"additions":[{"contents":"QQ==","path":"a.sql"}]`, `"deletions":[{"path":"old.txt"}]`} {
		if !strings.Contains(string(in), want) {
			t.Errorf("input lacks %s: %s", want, in)
		}
	}
	if !strings.HasPrefix(mutation.Query, "mutation") {
		t.Errorf("query %q", mutation.Query)
	}

	s.jsonOK("POST", "/repos/acme/web/git/tags", `{"sha":"tagobj"}`)
	s.jsonOK("POST", "/repos/acme/web/git/refs", `{}`)
	if err := c.CreateTag(context.Background(), webRepo, "go/12", "go", "unit12"); err != nil {
		t.Fatal(err)
	}
	req, ref := s.last()
	if req.URL.Path != "/repos/acme/web/git/refs" {
		t.Errorf("last request %s", req.URL.Path)
	}
	if !strings.Contains(ref, `"ref":"refs/tags/go/12"`) || !strings.Contains(ref, `"sha":"tagobj"`) {
		t.Errorf("ref body %s", ref)
	}

	sha, ok, err := c.BlobAt(context.Background(), webRepo, "db/none.sql", "stage")
	if err != nil || ok || sha != "" {
		t.Errorf("missing file: %q %v %v", sha, ok, err)
	}
	s.jsonOK("GET", "/repos/acme/web/contents/db/a b.sql", `{"type":"file","sha":"blob1"}`)
	if sha, ok, err := c.BlobAt(context.Background(), webRepo, "db/a b.sql", "stage"); err != nil || !ok || sha != "blob1" {
		t.Errorf("file: %q %v %v", sha, ok, err)
	}
}
