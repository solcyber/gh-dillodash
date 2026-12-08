package text

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// appendRun is how rows were built before Runs: each piece added to the
// last segment's Text while the style holds.
func appendRun(segs []Seg, s Seg) []Seg {
	if n := len(segs); n > 0 && segs[n-1].Style == s.Style {
		segs[n-1].Text += s.Text
		return segs
	}
	return append(segs, s)
}

// TestRunsMatchesAppend: Runs builds exactly the segments appending
// piece by piece did, for runs of one piece and many, empty pieces,
// multi-byte runes and a first piece's Extra.
func TestRunsMatchesAppend(t *testing.T) {
	pieces := []string{"─", "a", "", "  ", "日", "▌", "x y"}
	styles := []string{"rule", "fx.b7", "fx.b5", ""}
	rnd := rand.New(rand.NewPCG(1, 2))
	for trial := 0; trial < 2000; trial++ {
		var want []Seg
		var r Runs
		for i, n := 0, rnd.IntN(40); i < n; i++ {
			st := styles[rnd.IntN(len(styles))]
			switch rnd.IntN(3) {
			case 0:
				p := pieces[rnd.IntN(len(pieces))]
				want = appendRun(want, S(p, st))
				r.Add(p, st)
			case 1:
				ch := []rune("─é日x▐")[rnd.IntN(5)]
				want = appendRun(want, S(string(ch), st))
				r.AddRune(ch, st)
			default:
				s := Seg{Text: pieces[rnd.IntN(len(pieces))], Style: st, Extra: Attr(rnd.IntN(4))}
				want = appendRun(want, s)
				r.AddSeg(s)
			}
		}
		if got := r.Segs(); !reflect.DeepEqual(got, want) {
			t.Fatalf("trial %d:\n got %q\nwant %q", trial, got, want)
		}
	}
}

// TestRunsAllocs: a long run of one style is one string, not one per
// piece.
func TestRunsAllocs(t *testing.T) {
	allocs := testing.AllocsPerRun(100, func() {
		var r Runs
		for i := 0; i < 240; i++ {
			r.Add("─", "rule")
		}
		_ = r.Segs()
	})
	if allocs > 12 {
		t.Errorf("240 pieces of one run: %v allocs", allocs)
	}
}
