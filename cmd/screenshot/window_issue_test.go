package main

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/ui"
)

// TestWOnTheManifestsOwnDetail: an issue opens in the "issue" view, so W
// on the night's manifest, opened, used to do nothing. It offers and
// opens the window menu there, and is not offered on any other issue.
func TestWOnTheManifestsOwnDetail(t *testing.T) {
	glyphs.Use(glyphs.Unicode)
	theme.Setup(colorprofile.Ascii, false)
	fx.Motion = "off"
	frame := func(steps ...string) string {
		t.Helper()
		o, err := options(shot{Name: "window-issue"}, "test")
		if err != nil {
			t.Fatal(err)
		}
		frames, err := ui.SnapshotsWith(context.Background(), o, ui.SnapshotOptions{}, 140, 40, [][]string{steps})
		if err != nil || len(frames) != 1 {
			t.Fatalf("%v: %v (%d frames)", steps, err, len(frames))
		}
		return strings.Join(frames[0].Lines(), "\n")
	}
	manifest := frame(":", "20", "enter", "enter")
	if !strings.Contains(manifest, "infra#20") || !strings.Contains(manifest, "W  window") {
		t.Errorf("the manifest's detail does not offer W:\n%s", manifest)
	}
	if menu := frame(":", "20", "enter", "enter", "W"); !strings.Contains(menu, "/attend") {
		t.Errorf("W in the manifest's detail opened no menu:\n%s", menu)
	}
	if other := frame(":", "19", "enter", "enter"); !strings.Contains(other, "web-portal#19") || strings.Contains(other, "W  window") {
		t.Errorf("another issue offers W:\n%s", other)
	}
}
