package hygiene

import (
	"strings"
	"testing"
)

// TestTextReadsPastALongLine: a line over the scanner's 1 MiB buffer
// stopped the scan, and every line after it passed unread.
func TestTextReadsPastALongLine(t *testing.T) {
	key := Key("test")
	m := NewMatcher(key, []string{Hash(key, "zephyrbot")})
	text := "first line\n" + strings.Repeat("=", 2<<20) + "\nzephyrbot was here\r\n"
	hits := m.Text([]byte(text))
	if len(hits) == 0 || hits[0].Line != 3 {
		t.Errorf("hits %+v, want one on line 3", hits)
	}
}
