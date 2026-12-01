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
		"Co-authored-by: Zephyrbot <1234+zephyrbot@users.noreply.github.com>",   // 3: GitHub's, blanked
		"Signed-off-by: zephyrbot <99+zephyrbot[bot]@users.noreply.github.com>", // 4: blanked
		"Co-authored-by: Zephyrbot <zephyrbot@example.com>",                     // 5: a real address, kept
		"",                        // 6
		"asked zephyrbot to look", // 7: body text, kept
		"",                        // 8
		"Co-authored-by: Zephyrbot <1234+zephyrbot@users.noreply.github.com> and zephyrbot", // 9: more than a trailer, kept
		"",                                // 10
		"the trailer below sits in prose", // 11: a mixed paragraph is scanned whole
		"Co-authored-by: Zephyrbot <1234+zephyrbot@users.noreply.github.com>", // 12: kept
		"", // 13
		"  Co-authored-by: zephyrbot <1+x@users.noreply.github.com>", // 14: indented, kept
		"", // 15
		"Co-authored-by: see zephyrbot and every other thing this long name part hides from the scan <1+x@users.noreply.github.com>", // 16: name over 64, kept
	}, "\n")
	out := StripIdentityTrailers(msg)
	if got, want := strings.Count(out, "\n"), strings.Count(msg, "\n"); got != want {
		t.Fatalf("line count changed: %d, want %d", got, want)
	}
	if got, want := hitLines(m, out), []int{5, 7, 9, 12, 14, 16}; !equalInts(got, want) {
		t.Errorf("hits on lines %v, want %v", got, want)
	}
	// the strip, not the matcher, makes the difference
	if got, want := hitLines(m, msg), []int{3, 4, 5, 7, 9, 12, 14, 16}; !equalInts(got, want) {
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
