package widgets

import (
	"reflect"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// oldHazardSegs is HazardSegs as it was, growing a segment cell by cell.
func oldHazardSegs(width int, marching bool) []text.Seg {
	gl := []rune(glyphs.G("hazard"))
	if len(gl) == 0 {
		gl = []rune{'/', '\\'}
	}
	off := 0
	if marching {
		off = int(fx.Now() * 8)
	}
	var segs []text.Seg
	for i := 0; i < width; i++ {
		style := "hazard.dim"
		if ((i+off)/3)%2 == 0 {
			style = "hazard"
		}
		ch := string(gl[(i+off)%len(gl)])
		if n := len(segs); n > 0 && segs[n-1].Style == style {
			segs[n-1].Text += ch
		} else {
			segs = append(segs, text.S(ch, style))
		}
	}
	return segs
}

// TestHazardSegsMatchesOld: built with text.Runs, the hazard stripe is
// the same segments as it marches.
func TestHazardSegsMatchesOld(t *testing.T) {
	now := 0.0
	old := fx.Now
	fx.Now = func() float64 { return now }
	t.Cleanup(func() { fx.Now = old; glyphs.Use(glyphs.Unicode) })
	for _, gs := range []glyphs.Set{glyphs.Unicode, glyphs.ASCII, glyphs.Nerd} {
		glyphs.Use(gs)
		for step := 0; step < 50; step++ {
			now = float64(step) * 0.13
			for _, width := range []int{0, 1, 4, 7, 60} {
				for _, m := range []bool{false, true} {
					if got, want := HazardSegs(width, m), oldHazardSegs(width, m); !reflect.DeepEqual(got, want) {
						t.Fatalf("HazardSegs(%d, %v):\n got %q\nwant %q", width, m, got, want)
					}
				}
			}
		}
	}
}
