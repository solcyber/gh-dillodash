package main

import (
	"strings"
	"testing"
)

// TestManifestOffersW: on the open manifest (--demo-night, :20) the bar
// and the hint left W out at 100 columns although W worked, and W's menu
// offered to open the manifest already open.
func TestManifestOffersW(t *testing.T) {
	lines := screen(t, night, 100, 30, "w", ":", "20", "enter", "enter")
	bar, hint := lines[len(lines)-1], lines[len(lines)-2]
	if !strings.Contains(bar, "W  window") || !strings.Contains(hint, "W window") {
		t.Errorf("W is not offered on the manifest:\n%s\n%s", hint, bar)
	}
	menu := screen(t, night, 100, 30, "w", ":", "20", "enter", "enter", "W")
	if _, l := find(menu, "/release"); l == "" {
		t.Fatalf("no W menu:%s", dump(menu))
	}
	if _, l := find(menu, "open manifest #20"); l != "" {
		t.Errorf("the menu offers the manifest that is open:%s", dump(menu))
	}
	// from the list it still does
	list := screen(t, night, 100, 30, "w", "W")
	if _, l := find(list, "open manifest #20"); l == "" {
		t.Errorf("the list's W menu lost the manifest:%s", dump(list))
	}
}

// TestRunRowsSpeakTheirNumbers: x on the row labeled #412 named "run
// 7101", and its message stayed up after the cursor moved on, hiding
// that row's hint.
func TestRunRowsSpeakTheirNumbers(t *testing.T) {
	lines := screen(t, day, 100, 30, "x")
	status := lines[len(lines)-2]
	if !strings.Contains(status, "#412") || strings.Contains(status, "7101") {
		t.Errorf("x on #412: %q", status)
	}
	lines = screen(t, day, 100, 30, "x", "j")
	// the hint names the run as its row does: "infra run 413", never
	// "infra#413", which reads as an issue or a PR (2.17.1)
	if status := lines[len(lines)-2]; !strings.Contains(status, "→ infra run 413") || strings.Contains(status, "no jobs") {
		t.Errorf("the message outlived the move: %q", status)
	}
}

// TestEnterOpensAWaitingRun: Enter on a waiting run refused with a
// message whose URL was cut; it opens the run, as o does.
func TestEnterOpensAWaitingRun(t *testing.T) {
	lines := screen(t, day, 100, 30, "enter")
	if status := lines[len(lines)-2]; !strings.Contains(status, "opened https://github.com/acme/infra/actions/runs/7101") {
		t.Errorf("Enter on #412: %q", status)
	}
}

// TestGotoNamesEveryRepoTried: :9999 said "infra#9999: #9999 is not an
// issue in acme/infra" though it looks in every followed repo.
func TestGotoNamesEveryRepoTried(t *testing.T) {
	lines := screen(t, day, 100, 30, ":", "9999", "enter")
	if status := lines[len(lines)-2]; !strings.Contains(status, "no PR or issue #9999 in acme/infra, acme/web-portal") {
		t.Errorf(":9999: %q", status)
	}
}
