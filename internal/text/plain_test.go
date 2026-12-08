package text

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// The slow paths, as they were before the plain-rune fast paths: every
// non-ASCII string measured and cut through the grapheme segmenter. The
// fast paths must agree with them byte for byte.

func slowNextCluster(s string) (string, string) {
	if s[0] < 0x80 && (len(s) == 1 || s[1] < 0x80) && s[0] != '\r' {
		return s[:1], s[1:]
	}
	c := graphemes.FromString(s).First()
	if !utf8.ValidString(c) {
		n := 0
		for n < len(c) {
			r, size := utf8.DecodeRuneInString(c[n:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			n += size
		}
		c = c[:max(n, 1)]
	}
	return c, s[len(c):]
}

func slowCleanWidth(s string) int {
	if isASCII(s) {
		return len(s)
	}
	return ansi.StringWidth(s)
}

func slowWidth(s string) int {
	if isASCII(s) {
		return len(s)
	}
	if needsClean(s) {
		s = clean(s)
	}
	return slowCleanWidth(s)
}

func slowClusterWidth(c string) int {
	if len(c) == 1 && c[0] >= 0x20 && c[0] <= 0x7e {
		return 1
	}
	return ansi.StringWidth(c)
}

func slowClip(s string, cols int) string {
	if cols <= 0 {
		return ""
	}
	if isASCII(s) {
		if len(s) <= cols {
			return s
		}
		return s[:cols]
	}
	dirty := needsClean(s)
	used, end := 0, 0
	for rest := s; rest != ""; {
		var c string
		c, rest = slowNextCluster(rest)
		var w int
		if dirty {
			w = slowCleanWidth(cleanCluster(c, used))
		} else {
			w = slowClusterWidth(c)
		}
		if used+w > cols {
			return s[:end]
		}
		used += w
		end += len(c)
	}
	return s
}

// plainCorpus is text the fast paths must measure and cut as the slow
// ones do: the glyphs the views draw, and every kind of cluster that
// joins runes (marks, joiners, variation selectors, flags, conjuncts,
// jamo, prepended marks), controls, tabs and invalid bytes beside them.
var plainCorpus = []string{
	"", "hello", "─────", "━━┃│", "▐chip▌", "◆ ◈ ● ◦ √ » × · …", "\u00a0≡\u00a01 ",
	"stale · 3d", "»\u00a0v2026.10.27 @7e31c08 ", "−12", "▮▯▰▱", "⠋⠙⠹", "█▉▊▋▌▍▎▏",
	"日本語", "漢字 かな — “quotes” …", "क\u094dषत\u094dरिय", "क\u094dष", "👨\u200d👩\u200d👧 🇺🇸🇩🇪 👍🏽", "🇺🇸🇩",
	"éä", "e\u0301", "a\u0301b", "\u200d\u0301 leading marks", "☺\ufe0f", "⌚\ufe0e", "⌚", "#\ufe0f\u20e3",
	"x\u0605", "\u0605a", "\u0605", "\u1100\u1161\u11a8", "가\u11a8", "가가",
	"fix\tlint\t\tx", "\x1b[31mred\x1b[0m", "a\u0085b\r\nc\rd", "bad \xff\xfe byte", "─\xff",
	"  \t\t  ", "0\t\xd9", "\u00ad\u00ad", "a\u200bb", "\ufffd", "─\u0301", "▌\ufe0f",
	"\U0001F680 rocket", "\U000F0000 nerd", "\ue0a0 \uf113", "©®™", "‼⁉",
}

// fuzzSeeds is the checked-in FuzzClip corpus.
func fuzzSeeds(t *testing.T) []string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("testdata", "fuzz", "FuzzClip", "*"))
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, ln := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(ln, "string("); ok {
				s, err := strconv.Unquote(strings.TrimSuffix(v, ")"))
				if err != nil {
					t.Fatalf("%s: %v", f, err)
				}
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no FuzzClip seeds found")
	}
	return out
}

// randomPlain strings mix the corpus's pieces so joining runes land next
// to plain ones on both sides.
func randomPlain(rnd *rand.Rand, n int) []string {
	var pieces []string
	for _, s := range plainCorpus {
		for rest := s; rest != ""; {
			r, size := utf8.DecodeRuneInString(rest)
			if r == utf8.RuneError && size == 1 {
				pieces = append(pieces, rest[:1])
			} else {
				pieces = append(pieces, string(r))
			}
			rest = rest[size:]
		}
	}
	out := make([]string, n)
	for i := range out {
		var b strings.Builder
		for k := rnd.IntN(12); k >= 0; k-- {
			b.WriteString(pieces[rnd.IntN(len(pieces))])
		}
		out[i] = b.String()
	}
	return out
}

func checkPlain(t *testing.T, s string) {
	t.Helper()
	if got, want := Width(s), slowWidth(s); got != want {
		t.Fatalf("Width(%q) = %d, slow path %d", s, got, want)
	}
	if !needsClean(s) {
		if got, want := cleanWidth(s), slowCleanWidth(s); got != want {
			t.Fatalf("cleanWidth(%q) = %d, slow path %d", s, got, want)
		}
	}
	for n := 0; n <= slowWidth(s)+2; n++ {
		if got, want := Clip(s, n), slowClip(s, n); got != want {
			t.Fatalf("Clip(%q, %d) = %q, slow path %q", s, n, got, want)
		}
	}
	for rest, srest := s, s; rest != "" || srest != ""; {
		if rest == "" || srest == "" {
			t.Fatalf("NextCluster(%q): the walks end apart", s)
		}
		var c, sc string
		c, rest = NextCluster(rest)
		sc, srest = slowNextCluster(srest)
		if c != sc {
			t.Fatalf("NextCluster in %q: %q, slow path %q", s, c, sc)
		}
		if got, want := clusterWidth(c), slowClusterWidth(c); got != want {
			t.Fatalf("clusterWidth(%q) = %d, slow path %d", c, got, want)
		}
	}
}

// TestPlainMatchesSlow: Width, Clip, NextCluster and clusterWidth give
// what the grapheme-walking slow paths give, for the corpus, the FuzzClip
// seeds and random mixes of them, in Unicode and in ASCII-only mode.
func TestPlainMatchesSlow(t *testing.T) {
	t.Cleanup(func() { ASCIIOnly = false })
	rnd := rand.New(rand.NewPCG(7, 11))
	all := append(append(append([]string(nil), plainCorpus...), fuzzSeeds(t)...), randomPlain(rnd, 20000)...)
	for _, ascii := range []bool{false, true} {
		ASCIIOnly = ascii
		for _, s := range all {
			checkPlain(t, s)
			checkPlain(t, Clean(s))
		}
	}
}

// TestAloneRunes: a string of alone runes and printable ASCII is one
// cluster per rune, as wide as its runes' widths summed, checked against
// uax29 and ansi for every alone rune of the BMP and the emoji planes
// beside a spread of others and ASCII.
func TestAloneRunes(t *testing.T) {
	var alone []rune
	for r := rune(0x80); r < 0x20000; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		w, ok := runeFacts(r)
		if want := ansi.StringWidth(string(r)); w != want {
			t.Fatalf("runeFacts(%U) width %d, ansi %d", r, w, want)
		}
		if r >= 0x7f {
			if got := RuneWidth(r); got != w {
				t.Fatalf("RuneWidth(%U) = %d, want %d", r, got, w)
			}
		}
		if ok {
			alone = append(alone, r)
		}
	}
	if len(alone) < 1000 {
		t.Fatalf("only %d alone runes", len(alone))
	}
	rnd := rand.New(rand.NewPCG(3, 5))
	probes := []rune{'a', ' ', '#', '0', '~'}
	for i := 0; i < 64; i++ {
		probes = append(probes, alone[rnd.IntN(len(alone))])
	}
	for _, r := range alone {
		for _, p := range probes {
			for _, s := range []string{string(r) + string(p), string(p) + string(r)} {
				if n := clusters(s); n != 2 {
					t.Fatalf("%q (%U beside %U) is %d clusters", s, r, p, n)
				}
				wr, _ := runeFacts(r)
				wp := RuneWidth(p)
				if got := ansi.StringWidth(s); got != wr+wp {
					t.Fatalf("%q measures %d, runes sum to %d", s, got, wr+wp)
				}
			}
		}
	}
}

// FuzzPlainMatchesSlow: the fast paths agree with the slow ones on any
// text.
func FuzzPlainMatchesSlow(f *testing.F) {
	for _, s := range plainCorpus {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		checkPlain(t, s)
		checkPlain(t, Clean(s))
	})
}

// BenchmarkWidthGlyphs measures the glyph runs a frame draws most:
// rules, chip caps and labels with a symbol.
func BenchmarkWidthGlyphs(b *testing.B) {
	in := []string{strings.Repeat("─", 240), "▐", "▌", "◆ ", "stale · 3d", "»\u00a0land/docs-typo "}
	for b.Loop() {
		for _, s := range in {
			_ = Width(s)
			_ = Clip(s, 7)
		}
	}
}
