package external

import (
	"strings"
	"testing"
)

// TestSplitCommandByPlatform: the same value splits by POSIX rules or
// by the Windows rules (CommandLineToArgvW), chosen by the parameter.
func TestSplitCommandByPlatform(t *testing.T) {
	cases := []struct {
		in            string
		posix, window string // "|"-joined; "ERR" for an error
	}{
		{`C:\tools\vim.exe`, `C:toolsvim.exe`, `C:\tools\vim.exe`},
		{`"a b" c`, `a b|c`, `a b|c`},
		{`'a b' c`, `a b|c`, `a b|c`},
		{`'C:\Program Files\Vim\vim.exe' -f`, `C:\Program Files\Vim\vim.exe|-f`, `C:\Program Files\Vim\vim.exe|-f`},
		{`it's`, "ERR", "ERR"},
		{`say\"hi\"`, `say"hi"`, `say"hi"`},
		{`"C:\dir\\" x`, `C:\dir\|x`, `C:\dir\|x`},
		{`"open`, "ERR", "ERR"},
		{`tail\`, "ERR", `tail\`},
	}
	for _, c := range cases {
		for _, w := range []bool{false, true} {
			want := c.posix
			if w {
				want = c.window
			}
			got, err := splitCommand(c.in, w)
			s := strings.Join(got, "|")
			if err != nil {
				s = "ERR"
			}
			if s != want {
				t.Errorf("splitCommand(%s, windows=%v) = %q, want %q", c.in, w, s, want)
			}
		}
	}
}

// TestPagerWarning: a PAGER that does not split falls back to less, and
// says so (it fell back silently).
func TestPagerWarning(t *testing.T) {
	isolate(t)
	if w := PagerWarning(); w != "" {
		t.Errorf("unset: %q", w)
	}
	t.Setenv("PAGER", "'bad")
	if got := PagerCommand(); strings.Join(got, " ") != "less" {
		t.Errorf("fallback %q", got)
	}
	if w := PagerWarning(); !strings.Contains(w, `PAGER "'bad": unterminated single quote; using less`) {
		t.Errorf("warning %q", w)
	}
	t.Setenv("GH_PAGER", "bat -p")
	if w := PagerWarning(); w != "" {
		t.Errorf("GH_PAGER wins and parses: %q", w)
	}
}
