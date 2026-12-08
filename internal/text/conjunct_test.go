package text

import "testing"

// TestCutsAgreeWithWidth: Clip and NextCluster cut on the clusters Width
// measures. An Indic conjunct (क्ष, क + virama + ष, one cluster since
// Unicode 15.1's GB9c) is one cell to Width and must not be cut in two.
func TestCutsAgreeWithWidth(t *testing.T) {
	if c, rest := NextCluster("क्षa"); c != "क्ष" || rest != "a" {
		t.Errorf("NextCluster: %q %q", c, rest)
	}
	for _, s := range []string{
		"क्ष", "क्षत्रिय", // Devanagari conjuncts
		"👨\u200d👩\u200d👧x", // an emoji ZWJ sequence
		"🇺🇸🇩🇪",             // flags
		"éä",             // combining marks
		"👍🏽ok",
	} {
		sum := 0
		for rest := s; rest != ""; {
			var c string
			c, rest = NextCluster(rest)
			sum += Width(c)
		}
		if w := Width(s); sum != w {
			t.Errorf("%q: clusters sum to %d cells, Width says %d", s, sum, w)
		}
		if got := Clip(s, Width(s)); got != s {
			t.Errorf("Clip(%q, its width) = %q", s, got)
		}
		if got := FirstGrapheme(s); Clip(s, Width(got)) != got && Width(got) > 0 {
			t.Errorf("%q: Clip to the first cluster's width = %q, want %q", s, Clip(s, Width(got)), got)
		}
	}
}
