package scenes

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/theme"
)

// oldRun is how GleamSegs grew its segments before text.Runs.
func oldRun(segs []text.Seg, ch, st string) []text.Seg {
	if n := len(segs); n > 0 && segs[n-1].Style == st {
		segs[n-1].Text += ch
		return segs
	}
	return append(segs, text.S(ch, st))
}

// oldGleamSegs is GleamSegs as it was, cell by cell.
func oldGleamSegs(width, pos int) []text.Seg {
	if width <= 0 {
		return nil
	}
	p := fx.Wave(7.0, -float64(pos)*0.13)
	if !fx.Ambient || theme.Current() == theme.Mono || p > 0.5 {
		return []text.Seg{text.S(strings.Repeat(glyphs.G("rule"), width), "rule")}
	}
	g := int(p/0.5*float64(width+8)) - 4
	rule, gleam := glyphs.G("rule"), glyphs.G("gleam")
	var segs []text.Seg
	for i := 0; i < width; i++ {
		d := i - g
		if d < 0 {
			d = -d
		}
		st := "rule"
		switch {
		case d == 0:
			st = "fx.b7"
		case d <= 1:
			st = "fx.b5"
		case d <= 3:
			st = "fx.b3"
		}
		ch := gleam
		if st == "rule" {
			ch = rule
		}
		segs = oldRun(segs, ch, st)
	}
	return segs
}

// oldGlintChip is GlintChip as it was.
func oldGlintChip(label, style string, pos int, ambient, mono bool) []text.Seg {
	segs := Chip(label, style)
	if style != "chip.await" || pos < 0 || !ambient || mono {
		return segs
	}
	rs := []rune(label)
	g := int(fx.Wave(4.0, -float64(pos)*0.07)*float64(len(rs)+14)) - 6
	if g < -1 || g > len(rs) {
		return segs
	}
	out := []text.Seg{segs[0]}
	for i, ch := range rs {
		st := style
		switch d := i - g; {
		case d == 0:
			st = "chip.await.glint2"
		case d == 1 || d == -1:
			st = "chip.await.glint"
		}
		if len(out) > 1 && out[len(out)-1].Style == st {
			out[len(out)-1].Text += string(ch)
		} else {
			out = append(out, text.S(string(ch), st))
		}
	}
	return append(out, segs[len(segs)-1])
}

// TestRunBuildersMatchOld: the rule gleam and the chip glint, now built
// with text.Runs, give the segments they gave appending cell by cell, at
// every point of their animation.
func TestRunBuildersMatchOld(t *testing.T) {
	set := clock(t)
	oldAmb := fx.Ambient
	t.Cleanup(func() { fx.Ambient = oldAmb; glyphs.Use(glyphs.Unicode); theme.Setup(colorprofile.NoTTY, false) })
	fx.Ambient = true
	theme.Setup(colorprofile.TrueColor, false)
	for _, gs := range []glyphs.Set{glyphs.Unicode, glyphs.ASCII, glyphs.Nerd} {
		glyphs.Use(gs)
		for step := 0; step < 400; step++ {
			set(float64(step) * 0.037)
			for _, width := range []int{0, 1, 2, 5, 17, 80, 240} {
				for pos := 0; pos < 6; pos++ {
					if got, want := GleamSegs(width, pos), oldGleamSegs(width, pos); !reflect.DeepEqual(got, want) {
						t.Fatalf("GleamSegs(%d, %d) at %v:\n got %q\nwant %q", width, pos, fx.Now(), got, want)
					}
				}
			}
			for _, label := range []string{"", "x", "awaiting review", "日本語 review"} {
				for pos := -1; pos < 8; pos++ {
					got := GlintChip(label, "chip.await", pos, true, false)
					want := oldGlintChip(label, "chip.await", pos, true, false)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("GlintChip(%q, %d) at %v:\n got %q\nwant %q", label, pos, fx.Now(), got, want)
					}
				}
			}
		}
	}
}
