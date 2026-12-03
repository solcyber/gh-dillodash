package releasepr

import (
	"regexp"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

const (
	gateRequired  = `(?m)^\*\*Release gate [0-9.]+: `
	gateBlocked   = `(?m)^\*\*Release gate [0-9.]+: (BLOCKED|tracked)\*\*`
	gateUnblocked = `(?m)^Release-Waiver: [A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[0-9]+[ \t]*$`
)

func gateWF(t *testing.T) *Workflow {
	t.Helper()
	w, _ := newWF(t, true)
	w.cfg.RequiredLine = regexp.MustCompile(gateRequired)
	w.cfg.BlockedLine = regexp.MustCompile(gateBlocked)
	w.cfg.UnblockedLine = regexp.MustCompile(gateUnblocked)
	return w
}

// TestRequiredLineScope: required_line never applies to a hotfix, and
// with required_line_repos only to releases in those repos.
func TestRequiredLineScope(t *testing.T) {
	w := gateWF(t)
	pr := approved(makeRelease(relOpts{}), "alice")
	pr.Body = "Today's cut.\n"
	if what, _ := w.blockedWhy(pr); what != "no gate line" {
		t.Fatalf("a release without a gate line: %q", what)
	}
	hot := approved(makeRelease(relOpts{kind: KindHotfix}), "alice")
	hot.Body = "Login fix.\n"
	if what, _ := w.blockedWhy(hot); what != "" {
		t.Errorf("a hotfix reads blocked: %q", what)
	}
	w.cfg.RequiredLineRepos = []model.Repo{{Owner: "acme", Name: "api"}}
	if what, _ := w.blockedWhy(pr); what != "" {
		t.Errorf("a repo outside required_line_repos reads blocked: %q", what)
	}
	w.cfg.RequiredLineRepos = []model.Repo{{Owner: "ACME", Name: pr.Repo.Name}}
	if what, _ := w.blockedWhy(pr); what != "no gate line" {
		t.Errorf("a repo in required_line_repos: %q", what)
	}
}

// TestTheLastGateLineDecides: with several gate lines the last is the
// verdict; tracked blocks like BLOCKED until an owner/repo#N waiver; a
// waiver line without that shape clears nothing.
func TestTheLastGateLineDecides(t *testing.T) {
	w := gateWF(t)
	pr := approved(makeRelease(relOpts{}), "alice")
	for _, c := range []struct{ body, want string }{
		{"**Release gate 2.1: BLOCKED** · stage red\n\n**Release gate 2.1: pass** · re-run green\n", ""},
		{"**Release gate 2.1: pass** · green\n\n**Release gate 2.1: BLOCKED** · stage red\n", "Release gate 2.1: BLOCKED · stage red"},
		{"**Release gate 2.1: tracked** · new misses\n", "Release gate 2.1: tracked · new misses"},
		{"**Release gate 2.1: tracked** · new misses\n\nRelease-Waiver: acme/web#12\n", ""},
		{"**Release gate 2.1: tracked** · new misses\n\nRelease-Waiver: see the issue\n", "Release gate 2.1: tracked · new misses"},
	} {
		pr.Body = c.body
		if got := w.blockedLine(pr); got != c.want {
			t.Errorf("%q: %q, want %q", c.body, got, c.want)
		}
	}
	// without required_line, the last blocked_line match is the one shown
	w.cfg.RequiredLine = nil
	pr.Body = "**Release gate 2.1: BLOCKED** · first\n\n**Release gate 2.1: BLOCKED** · second\n"
	if got := w.blockedLine(pr); got != "Release gate 2.1: BLOCKED · second" {
		t.Errorf("last match: %q", got)
	}
}
