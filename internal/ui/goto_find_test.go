package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestGotoFindsInOneRequest: a bare number nothing lists read a PR and
// then an issue in each followed repo, one after another (ten requests
// for five repos), and an error in the first repo stopped the search.
// One aliased request says where #n is, a repo the token cannot see is
// skipped and named, and one read opens what was found.
func TestGotoFindsInOneRequest(t *testing.T) {
	web := model.Repo{Owner: "acme", Name: "web"}
	etl := model.Repo{Owner: "acme", Name: "etl-jobs"}
	h := newHarness(t, infra, portal, web, etl)
	h.load()
	far := issue(etl, 451, "nightly load ran late", "carol")
	h.gh.Issues[far.Ident()] = far
	h.gh.Hidden = map[model.Repo]bool{infra: true}
	h.gh.Fail = map[string]error{"pr_detail": &ghapi.Error{Status: 502, Message: "Bad Gateway"}} // a PR read would fail the search
	h.m.tp.Prompt = func(string, workflow.PromptOpts) (string, bool) { return "451", true }
	h.key(':')
	if h.gh.Finds != 1 {
		t.Errorf("%d find requests, want 1", h.gh.Finds)
	}
	if h.m.view != ViewDetail || h.m.detailRef() != "etl-jobs#451" {
		t.Fatalf("view=%s ref=%s status=%q err=%q", h.m.view, h.m.detailRef(), h.m.status, h.m.errText)
	}

	h.named("esc")
	h.m.tp.Prompt = func(string, workflow.PromptOpts) (string, bool) { return "9999", true }
	h.key(':')
	want := "no PR or issue #9999 in acme/web-portal, acme/web, acme/etl-jobs; not visible to this token: acme/infra"
	if got := h.m.status + h.m.errText; !strings.Contains(got, want) {
		t.Errorf("the miss: %q\nwant %q", got, want)
	}
	if h.gh.Finds != 2 {
		t.Errorf("%d find requests after two misses-or-hits, want 2", h.gh.Finds)
	}
}
