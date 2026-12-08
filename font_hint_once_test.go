package main

import (
	"strings"
	"testing"
)

// TestFontSSHHintPrintsOnce: over SSH, font check printed the copy-it-
// over hint twice (in the result's notes, then again).
func TestFontSSHHintPrintsOnce(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "XDG_DATA_HOME": home + "/data", "LOCALAPPDATA": home + "/local", "WSL_DISTRO_NAME": "",
		"SSH_CONNECTION": "192.0.2.1 50000 192.0.2.2 22", "SSH_TTY": "/dev/pts/1", "USER": "alice",
	} {
		t.Setenv(k, v)
	}
	out := capture(t, func() { _ = run([]string{"font", "check"}) })
	if n := strings.Count(out, "this is an SSH session"); n != 1 {
		t.Errorf("the SSH hint is printed %d times:\n%s", n, out)
	}
}
