package text

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzClip: the cutting helpers keep to their width as drawn (Width is
// the drawn width), cut whole clusters, and Clip returns a prefix; for
// raw and for cleaned text alike.
func FuzzClip(f *testing.F) {
	for _, s := range []string{
		"", "hello", "日本語", "क्षत्रिय", "👨\u200d👩\u200d👧 🇺🇸🇩🇪 👍🏽", "éä",
		"fix\tlint\t\tx", "\x1b[31mred\x1b[0m", "a\u0085b\r\nc\rd", "bad \xff\xfe byte",
		"\u200d́ leading marks", "🇺🇸🇩", "  \t\t  ",
	} {
		f.Add(s, 0)
		f.Add(s, 5)
		f.Add(s, 13)
	}
	f.Fuzz(func(t *testing.T, s string, n int) {
		if n < 0 {
			n = -n
		}
		n %= 200
		for _, in := range []string{s, Clean(s)} {
			c := Clip(in, n)
			if !strings.HasPrefix(in, c) {
				t.Fatalf("Clip(%q, %d) = %q, not a prefix", in, n, c)
			}
			if w := Width(c); w > n {
				t.Fatalf("Width(Clip(%q, %d)) = %d", in, n, w)
			}
			if w := Width(Clean(c)); w != Width(c) {
				t.Fatalf("Clip(%q, %d) = %q measures %d, draws %d", in, n, c, Width(c), w)
			}
			if w := Width(Ellip(in, n)); w > n {
				t.Fatalf("Width(Ellip(%q, %d)) = %d", in, n, w)
			}
			if w := Width(EllipLeft(in, n)); w > n {
				t.Fatalf("Width(EllipLeft(%q, %d)) = %d", in, n, w)
			}
			if w := Width(Pad(in, n)); w != n {
				t.Fatalf("Width(Pad(%q, %d)) = %d, want exactly %d", in, n, w, n)
			}
			// a cut never splits a cluster: c ends where one ends
			at := 0
			for rest := in; at < len(c) && rest != ""; {
				var cl string
				cl, rest = NextCluster(rest)
				at += len(cl)
			}
			if at != len(c) {
				t.Fatalf("Clip(%q, %d) = %q ends inside a cluster", in, n, c)
			}
		}
		if cs := Clean(s); !utf8.ValidString(cs) || Clean(cs) != cs {
			t.Fatalf("Clean(%q) = %q: not valid UTF-8, or not settled", s, cs)
		}
	})
}
