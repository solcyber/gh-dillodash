package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestRelativeLinkUnderASymlinkedDir: ~/bin links to /data/bin, and
// ~/bin/config.toml links to ../opt/config.toml. The kernel reads
// /data/opt/config.toml; the write goes there, not to ~/opt.
func TestRelativeLinkUnderASymlinkedDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root := t.TempDir()
	data, home := filepath.Join(root, "data"), filepath.Join(root, "home")
	for _, d := range []string{filepath.Join(data, "bin"), filepath.Join(data, "opt"), home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	real := filepath.Join(data, "opt", "config.toml")
	if err := os.WriteFile(real, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(data, "bin"), filepath.Join(home, "bin")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "bin", "config.toml")
	if err := os.Symlink(filepath.Join("..", "opt", "config.toml"), link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(link, []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(real); string(b) != "new\n" {
		t.Errorf("the real target was not written: %q", b)
	}
	if _, err := os.Stat(filepath.Join(home, "opt")); err == nil {
		t.Error("a stray file was written beside the link's parent")
	}
}
