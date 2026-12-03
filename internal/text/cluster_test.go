package text

import (
	"testing"

	"github.com/rivo/uniseg"
)

// TestNextClusterMatchesUniseg: the fast split gives the same clusters as
// uniseg's full grapheme walk, ASCII, combining marks, emoji sequences,
// flags, CRLF and wide glyphs included.
func TestNextClusterMatchesUniseg(t *testing.T) {
	for _, s := range []string{
		"plain ascii #123 ▐chip▌",
		"e\u0301 cafe\u0301 a\u0308b",
		"👍🏽 👨‍👩‍👧 🇺🇸🇩🇪 ok",
		"a\r\nb",
		"漢字 かな — “quotes” …",
		"x",
	} {
		var want []string
		g := uniseg.NewGraphemes(s)
		for g.Next() {
			want = append(want, g.Str())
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
