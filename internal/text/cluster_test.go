package text

import (
	"testing"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// TestNextClusterMatchesUax29: the fast split gives the same clusters as
// uax29's full grapheme walk, ASCII, combining marks, emoji sequences,
// flags, CRLF, Indic conjuncts and wide glyphs included.
func TestNextClusterMatchesUax29(t *testing.T) {
	for _, s := range []string{
		"plain ascii #123 ▐chip▌",
		"é café äb",
		"👍🏽 👨\u200d👩\u200d👧 🇺🇸🇩🇪 ok",
		"a\r\nb",
		"漢字 かな — “quotes” …",
		"क्षत्रिय",
		"x",
	} {
		var want []string
		g := graphemes.FromString(s)
		for g.Next() {
			want = append(want, g.Value())
		}
		var got []string
		for rest := s; rest != ""; {
			var c string
			c, rest = NextCluster(rest)
			got = append(got, c)
		}
		if len(got) != len(want) {
			t.Fatalf("%q: got %q, want %q", s, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%q: got %q, want %q", s, got, want)
			}
		}
	}
}
