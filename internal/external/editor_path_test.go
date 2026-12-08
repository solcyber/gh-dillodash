package external

import (
	"strings"
	"testing"
)

// TestEditorPathOnWindows: on Windows a backslash is a path separator,
// not an escape: EDITOR=C:\tools\vim.exe ran C:toolsvim.exe.
func TestEditorPathOnWindows(t *testing.T) {
	isolate(t)
	goos = "windows"
	for in, want := range map[string]string{
		`C:\tools\vim.exe`: `C:\tools\vim.exe`,
		`"C:\Program Files\Notepad++\notepad++.exe" -multiInst`: `C:\Program Files\Notepad++\notepad++.exe|-multiInst`,
		`code.cmd --wait`: `code.cmd|--wait`,
	} {
		t.Setenv("EDITOR", in)
		if argv, err := EditorCommand(); err != nil || strings.Join(argv, "|") != want {
			t.Errorf("EDITOR=%s: %q %v, want %q", in, argv, err, want)
		}
	}
	goos = "linux"
	t.Setenv("EDITOR", `nano\ -w`)
	if argv, _ := EditorCommand(); strings.Join(argv, "|") != "nano -w" {
		t.Errorf("POSIX rules elsewhere: %q", argv)
	}
}
