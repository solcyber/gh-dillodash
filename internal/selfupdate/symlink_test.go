package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestInstallThroughASymlink: a binary on PATH that links to a build
// elsewhere (a package manager's layout) stays a link: the file it
// points to is replaced, keeps its mode, and its .prev sits beside it,
// where a rollback finds it.
func TestInstallThroughASymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	m := newMachine(t)
	real := filepath.Join(filepath.Dir(filepath.Dir(m.bin)), "opt", "dillodash-1.5.2")
	write(t, real, "old linked binary", 0o750)
	os.Remove(m.bin)
	if err := os.Symlink(real, m.bin); err != nil {
		t.Fatal(err)
	}
	body := []byte("new binary v1.5.4")
	in := m.installer(&fakeDL{body: body}, nil)
	res := in.Install(context.Background(), release("v1.5.4", body), "v1.5.2")
	if res.Err != nil {
		t.Fatalf("install: %v %q", res.Err, res.Notes)
	}
	if st, err := os.Lstat(m.bin); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link became a file: %v", err)
	}
	if read(t, real) != string(body) || read(t, real+".prev") != "old linked binary" {
		t.Errorf("target %q, prev beside it", read(t, real))
	}
	if st, _ := os.Stat(real); st.Mode().Perm() != 0o750 {
		t.Errorf("mode %o, want the old 0750", st.Mode().Perm())
	}
	in.Rollback()
	if st, err := os.Lstat(m.bin); err != nil || st.Mode()&os.ModeSymlink == 0 || read(t, real) != "old linked binary" {
		t.Errorf("rollback: %v %q", err, read(t, real))
	}
}
