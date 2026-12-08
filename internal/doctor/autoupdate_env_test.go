package doctor

import (
	"strings"
	"testing"
)

// TestAutoUpdateLineNamesTheRealCause: an unrecognized
// DILLODASH_AUTO_UPDATE changes nothing, so it is never named as what
// turned auto-update off; the line says it was ignored.
func TestAutoUpdateLineNamesTheRealCause(t *testing.T) {
	var out strings.Builder
	AutoUpdate(&out, false, "nope")
	s := out.String()
	if !strings.HasPrefix(s, "auto-update: off ([update] auto = false)") || !strings.Contains(s, "DILLODASH_AUTO_UPDATE=nope is not 0 or 1") {
		t.Errorf("got %q", s)
	}
	out.Reset()
	AutoUpdate(&out, true, "maybe")
	if s := out.String(); !strings.HasPrefix(s, "auto-update: on") || !strings.Contains(s, "ignored") {
		t.Errorf("on, with a bad value: %q", s)
	}
}
