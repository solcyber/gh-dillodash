package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// refreshNow starts a refresh and lands it.
func refreshNow(h *harness) {
	h.m.mu.Lock()
	h.m.refresh(false)
	h.m.mu.Unlock()
	h.pump()
}

// TestActionErrorOutlivesTheRefresh: an action's error stays up through
// the refresh it set off (D and H refresh right after failing); a key
// puts it away. A refresh's own error is taken back by the next clean
// refresh, as before.
func TestActionErrorOutlivesTheRefresh(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.m.mu.Lock()
	h.m.fail("deployment approval of #101 failed: 422")
	h.m.mu.Unlock()
	refreshNow(h)
	if !strings.Contains(h.m.errText, "deployment approval of #101 failed") {
		t.Fatalf("the refresh wiped the action's error: %q", h.m.errText)
	}
	h.key('j') // at once: a repeating key has not read it
	if h.m.errText == "" {
		t.Fatal("a key the moment the error landed put it away")
	}
	h.m.mu.Lock()
	h.m.errAt -= errReadSecs // it has been up a moment
	h.m.mu.Unlock()
	h.key('j')
	if h.m.errText != "" {
		t.Errorf("a key leaves the error up: %q", h.m.errText)
	}

	h.gh.Fail["list"] = &ghapi.Error{Status: 502, Message: "bad gateway"}
	refreshNow(h)
	if h.m.errText == "" {
		t.Fatal("the failed refresh said nothing")
	}
	delete(h.gh.Fail, "list")
	refreshNow(h)
	if h.m.errText != "" {
		t.Errorf("a clean refresh leaves the last one's error up: %q", h.m.errText)
	}
}

// TestDetailRefreshErrorNamesTheItemRead: a refresh that could not
// re-read the open detail names the item it read, not whatever is open
// when it lands, and e has it.
func TestDetailRefreshErrorNamesTheItemRead(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.named("enter") // #101
	delete(h.gh.PRs, model.Ident{Repo: infra, Number: 101})
	h.m.mu.Lock()
	h.m.refresh(false)
	// the issue opened while that refresh was out
	h.m.detail, h.m.detailKind, h.m.detailListed = h.gh.Open[infra].Issues[0], "issue", nil
	h.m.mu.Unlock()
	h.pump()
	if !strings.Contains(h.m.errText, "couldn't refresh #101") {
		t.Errorf("errText = %q, want it to name #101", h.m.errText)
	}
	if !strings.Contains(h.m.lastMsg, "couldn't refresh #101") {
		t.Errorf("e shows %q", h.m.lastMsg)
	}
}
