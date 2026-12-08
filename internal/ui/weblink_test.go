package ui

import "testing"

// o and y act only on an http(s) link: anything else is neither opened
// nor copied, and the status says why.
func TestOpenOrCopyRefusesOtherSchemes(t *testing.T) {
	h := newHarness(t)
	h.m.openOrCopy("file:///etc/passwd")
	if len(h.opened) != 0 || len(h.copied) != 0 {
		t.Errorf("opened %q copied %q", h.opened, h.copied)
	}
	if h.m.status == "" {
		t.Error("the status says why")
	}
	h.m.openOrCopy("https://github.com/acme/infra/pull/124")
	if len(h.opened) != 1 {
		t.Errorf("an https link opens: %q", h.opened)
	}
}
