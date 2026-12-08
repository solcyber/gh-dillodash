package fx

import (
	"math"
	"reflect"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// oldScannerSegs is ScannerSegs as it was, growing a segment cell by
// cell.
func oldScannerSegs(width int, t float64) []text.Seg {
	head := Tri(t) * float64(width-1)
	gleam, rule := glyphs.G("gleam"), glyphs.G("rule")
	var segs []text.Seg
	for i := 0; i < width; i++ {
		d := math.Abs(float64(i) - head)
		var st string
		switch {
		case d < 1:
			st = "fx.b7"
		case d < 2.5:
			st = "fx.b6"
		case d < 4.5:
			st = "fx.b5"
		case d < 7:
			st = "fx.b4"
		case d < 10:
			st = "fx.b2"
		default:
			st = "rule"
		}
		ch := gleam
		if st == "rule" {
			ch = rule
		}
		if n := len(segs); n > 0 && segs[n-1].Style == st {
			segs[n-1].Text += ch
		} else {
			segs = append(segs, text.S(ch, st))
		}
	}
	return segs
}

// TestScannerSegsMatchesOld: built with text.Runs, the scanner bar is the
// same segments at every phase and width.
func TestScannerSegsMatchesOld(t *testing.T) {
	t.Cleanup(func() { glyphs.Use(glyphs.Unicode) })
	for _, gs := range []glyphs.Set{glyphs.Unicode, glyphs.ASCII, glyphs.Nerd} {
		glyphs.Use(gs)
		for _, width := range []int{0, 1, 3, 12, 80, 240} {
			for step := 0; step <= 200; step++ {
				p := float64(step) / 200
				if got, want := ScannerSegs(width, p), oldScannerSegs(width, p); !reflect.DeepEqual(got, want) {
					t.Fatalf("ScannerSegs(%d, %v):\n got %q\nwant %q", width, p, got, want)
				}
			}
		}
	}
}
