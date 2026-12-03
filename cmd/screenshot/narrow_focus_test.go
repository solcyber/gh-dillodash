package main

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/ui"
)

// screen draws a demo fixture at w x h after the steps and returns its
// lines: the day's (--demo), the night's (--demo-night) or the agent's
// (--demo-agent), as the offline demos show them.
func screen(t *testing.T, s shot, w, h int, steps ...string) []string {
	t.Helper()
	glyphs.Use(glyphs.Unicode)
	theme.Setup(colorprofile.Ascii, false)
	fx.Motion = "off"
	o, err := options(s, "test")
	if err != nil {
		t.Fatal(err)
	}
	frames, err := ui.SnapshotsWith(context.Background(), o, ui.SnapshotOptions{}, w, h, [][]string{steps})
	if err != nil || len(frames) != 1 {
		t.Fatalf("%v: %v (%d frames)", steps, err, len(frames))
	}
	return frames[0].Lines()
}

var (
	day   = shot{Name: "narrow"}
	night = shot{Name: "narrow", Night: true}
	agent = shot{Name: "narrow", Agent: true}
)

func find(lines []string, sub string) (int, string) {
	for i, l := range lines {
		if strings.Contains(l, sub) {
			return i, l
		}
	}
	return -1, ""
}

func dump(lines []string) string { return "\n" + strings.Join(lines, "\n") }

// TestNightHeaderDropsWholeFields: at 80x24 the night's header lost the
// attendee's name ("#20  attending:"), at 60x20 half a word
// ("attendi"); a field now shows whole or not at all.
func TestNightHeaderDropsWholeFields(t *testing.T) {
	for _, size := range [][2]int{{140, 40}, {100, 30}, {80, 24}, {60, 20}} {
		lines := screen(t, night, size[0], size[1], "w")
		_, head := find(lines, "window 2031-04-16")
		if head == "" {
			t.Fatalf("%dx%d: no night header%s", size[0], size[1], dump(lines))
		}
		if strings.Contains(head, "attendi") && !strings.Contains(head, "attending: @alice") {
			t.Errorf("%dx%d: the attendance is cut: %q", size[0], size[1], head)
		}
		if size[0] == 140 && !strings.Contains(head, "attending: @alice  #20") {
			t.Errorf("140 columns show the attendance and the manifest: %q", head)
		}
	}
}

// TestWMenuWrapsItsEntries: at 100x30 the W menu on db-migrations#64
// read "…it needs a fresh approve to" and stopped; the entry wraps.
func TestWMenuWrapsItsEntries(t *testing.T) {
	lines := screen(t, night, 100, 30, "w", "j", "W")
	if _, l := find(lines, "queue again"); l == "" {
		t.Errorf("the cancel entry is cut:%s", dump(lines))
	}
}

// TestFortressKeepsWholeWords: at 80x24 the tallies ended "8 r" and a
// message "Scouts sent out fo".
func TestFortressKeepsWholeWords(t *testing.T) {
	lines := screen(t, day, 80, 24, "d")
	if !regexp.MustCompile(`\d+ (dwarves|goblins|ruins|statues|merchants)$`).MatchString(strings.TrimRight(lines[1], " ")) {
		t.Errorf("the tallies end mid-word: %q", lines[1])
	}
	for _, l := range lines[2:5] {
		if strings.Contains(l, "Scouts") && !strings.Contains(l, "…") && !strings.Contains(l, "commits") {
			t.Errorf("a message is cut with no ellipsis: %q", l)
		}
	}
}

// TestTurnChipKeepsBothEdges: at 60x20 the release's chip in "your turn"
// lost its closing cap and ran into the key's words.
func TestTurnChipKeepsBothEdges(t *testing.T) {
	lines := screen(t, day, 60, 20)
	_, l := find(lines, "#91")
	open, shut := strings.Index(l, "▐"), strings.Index(l, "▌")
	if open < 0 || shut < open || !strings.Contains(l[shut:], "A  approve") {
		t.Errorf("the chip is open-ended: %q%s", l, dump(lines))
	}
}

// TestDetailHeaderKeepsItsFields: at 80 columns a PR's detail split
// "+84 −12 in 2" from "files".
func TestDetailHeaderKeepsItsFields(t *testing.T) {
	lines := screen(t, day, 80, 24, "j", "j", "j", "enter")
	if _, l := find(lines, "+84 −12 in 2 files"); l == "" || !strings.Contains(l, "CI √√√") {
		t.Errorf("the diffstat or CI is split:%s", dump(lines))
	}
}

// TestFilterPromptFitsOneLine: at 80 columns the filter's question took
// two lines.
func TestFilterPromptFitsOneLine(t *testing.T) {
	lines := screen(t, day, 80, 24, "/")
	if _, l := find(lines, "filter #number"); l == "" || !strings.Contains(l, "Esc restores):") {
		t.Errorf("the filter prompt wraps:%s", dump(lines))
	}
}

// TestHelpKeepsKeysWithTheirWords: at 80 columns the help ended lines on
// a lone key ("…   X") with its words below, and split "/approve <id>".
func TestHelpKeepsKeysWithTheirWords(t *testing.T) {
	lines := screen(t, day, 80, 140, "?")
	lone := regexp.MustCompile(`   [A-Z↵]\s+│\s*$`) // an entry's key, three spaces after the one before
	for _, l := range lines {
		if lone.MatchString(l) {
			t.Errorf("a key ends a line apart from its words: %q", l)
		}
	}
	for _, want := range []string{"X  reject or cancel it", "M  last resort", "/approve <id>"} {
		if _, l := find(lines, want); l == "" {
			t.Errorf("%q is split:%s", want, dump(lines))
		}
	}
}

// columns is where each of subs starts on the rows of one section.
func columns(t *testing.T, lines []string, from, to string, subs func(string) []string) [][]int {
	t.Helper()
	a, _ := find(lines, from)
	if a < 0 {
		t.Fatalf("no %q%s", from, dump(lines))
	}
	var out [][]int
	for _, l := range lines[a+1:] {
		if strings.Contains(l, to) || strings.HasPrefix(strings.TrimSpace(l), "→") {
			break
		}
		var cols []int
		for _, s := range subs(l) {
			cols = append(cols, len([]rune(l[:strings.Index(l, s)])))
		}
		out = append(out, cols)
	}
	return out
}

// TestSectionsShareAGrid: at 140x40 the agent's "with Ada" section put
// an issue's author at column 41 and the PRs' at 48, and "your turn"
// placed its runs', release's, PR's and deployment's chips and titles
// at different columns.
func TestSectionsShareAGrid(t *testing.T) {
	lines := screen(t, agent, 140, 40)
	who := columns(t, lines, "with Ada", "issues", func(l string) []string {
		for _, n := range []string{" Ada ", " fen "} {
			if strings.Contains(l, n) {
				return []string{n}
			}
		}
		t.Fatalf("no author on %q", l)
		return nil
	})
	for _, c := range who[1:] {
		if c[0] != who[0][0] {
			t.Errorf("with Ada: authors at %v%s", who, dump(lines))
			break
		}
	}
	if _, l := find(lines, "category:"); !strings.Contains(l, "▐category:security▌") {
		t.Errorf("the label chip is cut with room to spare: %q", l)
	}

	// your turn: the rows that fit join one grid (the runs and the
	// release); a row that would lose part of its title to it keeps its
	// own layout and its whole title
	lines = screen(t, day, 140, 40)
	a, _ := find(lines, "your turn")
	b, _ := find(lines, "pull requests")
	at := -1
	for _, title := range []string{"deploy tier=prod", "deploy tier=stg", "release/2026-10-28"} {
		i, l := find(lines[a:b], title)
		if i < 0 {
			t.Fatalf("no %q in your turn%s", title, dump(lines))
		}
		col := len([]rune(l[:strings.Index(l, title)]))
		if at >= 0 && col != at {
			t.Errorf("your turn: %q at %d, the row above's title at %d%s", title, col, at, dump(lines))
		}
		at = col
	}
	for _, whole := range []string{"widen the deploy role to the warehouse functions", "waiting for store revi"} { // as much as without the grid
		if i, _ := find(lines[a:b], whole); i < 0 {
			t.Errorf("your turn cut %q to fit the grid%s", whole, dump(lines))
		}
	}
}
