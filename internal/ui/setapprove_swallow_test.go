package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestTheKeyThatMeetsAWithdrawnConfirmIsSwallowed: the key pressed at a
// set's confirm that is withdrawn as it lands was meant for the confirm;
// it must not act on the screen under it (z toggling subdued mode).
func TestTheKeyThatMeetsAWithdrawnConfirmIsSwallowed(t *testing.T) {
	open := false
	h := newHarness(t)
	set, err := workflow.NewSet(nil, windowStub{open: &open})
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	var ns []int
	h.gh.Mutate(func() {
		lr := h.gh.Open[infra]
		for n := 110; n < 140; n++ {
			p := pr(infra, n, fmt.Sprintf("change %d", n), "bob", false)
			p.HeadRefOid = strings.Repeat("c", 40)
			lr.PRs = append(lr.PRs, p)
			d := *p
			h.gh.PRs[p.Ident()] = &d
			ns = append(ns, n)
		}
		h.gh.Open[infra] = lr
	})
	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	h.load()
	h.mark(ns...)
	h.key('A')
	if h.m.modal == nil {
		t.Fatalf("no confirm: %q", h.m.status)
	}
	was := fx.Subdued()
	open = true // the release window opens while the question is up
	h.key('z')
	if fx.Subdued() != was {
		t.Errorf("the key that met a withdrawn confirm toggled subdued mode; status %q", h.m.status)
	}
	if !strings.Contains(h.m.status, "nothing was posted") {
		t.Errorf("the withdrawal is said: %q", h.m.status)
	}
}
