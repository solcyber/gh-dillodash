package external

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// TestPagerPrints: cat (gh's "no pager") prints and exits; a pager that
// pages does not.
func TestPagerPrints(t *testing.T) {
	for argv, want := range map[string]bool{"cat": true, "/bin/cat": true, `C:\tools\CAT.EXE`: goos == "windows", "less -R": false, "": false} {
		if got := PagerPrints(strings.Fields(argv)); got != want {
			t.Errorf("%q: %v, want %v", argv, got, want)
		}
	}
}

type exited int

func (e exited) Error() string { return "exit status" }
func (e exited) ExitCode() int { return int(e) }

// TestPagerFailure: a non-zero exit is the pager's own answer, not a
// start that failed.
func TestPagerFailure(t *testing.T) {
	if got := PagerFailure([]string{"less", "/tmp/x"}, exited(2)); got != "the pager (less) exited with status 2" {
		t.Errorf("exit: %q", got)
	}
	if got := PagerFailure([]string{"nopager"}, exec.ErrNotFound); !strings.HasPrefix(got, "couldn't start the pager (nopager): ") {
		t.Errorf("start: %q", got)
	}
	if got := PagerFailure([]string{"less"}, errors.Join(errors.New("wrapped"), exited(1))); !strings.Contains(got, "exited with status 1") {
		t.Errorf("wrapped exit: %q", got)
	}
}

// TestHoldForEnter: what the command printed stays until Enter, and the
// command's own error comes back.
func TestHoldForEnter(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	var out strings.Builder
	in := strings.NewReader("\nj")
	cmd := exec.Command("sh", "-c", "echo printed; exit 3")
	cmd.Stdin = strings.NewReader("") // the terminal's input is the hold's alone here
	h := &HoldForEnter{Cmd: cmd}
	h.SetStdin(in)
	h.SetStdout(&out)
	h.SetStderr(&out)
	err := h.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 3 {
		t.Errorf("err = %v, want the command's exit 3", err)
	}
	if got := out.String(); !strings.HasPrefix(got, "printed\n") || !strings.Contains(got, "press Enter") {
		t.Errorf("out = %q", got)
	}
	if in.Len() != 1 {
		t.Errorf("Enter, and only Enter, is read: %d bytes left, want 1", in.Len())
	}
}
