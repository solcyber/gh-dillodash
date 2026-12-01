package hygiene

import (
	"strings"
	"testing"
)

func TestStripIdentityTrailersBlanksOnlyNoreplyTrailers(t *testing.T) {
	key := Key("trailer-test-key")
	m := NewMatcher(key, []string{Hash(key, "zephyrbot")})
	msg := strings.Join([]string{
		"fix: the widget (#12)", // 1
		"",                      // 2
		"Co-authored-by: Zephyrbot <1234+zephyrbot@users.noreply.github.com>",               // 3: GitHub's, blanked
		"Signed-off-by: zephyrbot <99+zephyrbot[bot]@users.noreply.github.com>",             // 4: blanked
		"Co-authored-by: Zephyrbot <zephyrbot@example.com>",                                 // 5: a real address, kept
		"asked zephyrbot to look",                                                           // 6: body text, kept
		"Co-authored-by: Zephyrbot <1234+zephyrbot@users.noreply.github.com> and zephyrbot", // 7: more than a trailer, kept
	}, "\n")
	out := StripIdentityTrailers(msg)
	if got, want := strings.Count(out, "\n"), strings.Count(msg, "\n"); got != want {
		t.Fatalf("line count changed: %d, want %d", got, want)
	}
	if got, want := hitLines(m, out), []int{5, 6, 7}; !equalInts(got, want) {
		t.Errorf("hits on lines %v, want %v", got, want)
	}
	// the strip, not the matcher, makes the difference
	if got, want := hitLines(m, msg), []int{3, 4, 5, 6, 7}; !equalInts(got, want) {
		t.Errorf("unstripped: hits on lines %v, want %v", got, want)
	}
}

// hitLines is the distinct lines with a hit, in order.
func hitLines(m *Matcher, text string) []int {
	var lines []int
	for _, h := range m.Text([]byte(text)) {
		if len(lines) == 0 || lines[len(lines)-1] != h.Line {
			lines = append(lines, h.Line)
		}
	}
	return lines
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
