package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
)

// TestAHalfDoneMemberIsNotCountedApproved: a terraform member whose
// /approve posted but whose review failed is not "approved", and nothing
// celebrates it.
func TestAHalfDoneMemberIsNotCountedApproved(t *testing.T) {
	h := tfSetWorld(t, 0)
	fx.Motion = "full"
	t.Cleanup(func() { fx.Motion = "off" })
	h.mark(103)
	h.gh.Fail["approve"] = &ghapi.Error{Status: 422, Message: "Unprocessable"}
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('A')
	if got := h.gh.CallsFor("comment"); len(got) != 1 {
		t.Fatalf("the /approve on #103 posted: %+v", got)
	}
	if s := h.m.status; strings.Contains(s, "approved 1") || !strings.Contains(s, "#103: /approve posted, but its review approval failed") {
		t.Errorf("#103 is reported half done, not approved: %q", s)
	}
	if _, live := h.m.fx.Elapsed("confetti"); live {
		t.Error("no confetti for a set that approved nothing whole")
	}
}
