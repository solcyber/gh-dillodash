package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestBackupsInOneSecondKeepEachOther: the stamp has one-second
// resolution, so a third backup within the second got the second's
// name and overwrote it; it takes a counter.
func TestBackupsInOneSecondKeepEachOther(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	now := time.Date(2026, 11, 9, 15, 30, 0, 0, time.UTC)
	want := []string{p + ".bak", p + ".bak.20261109T153000Z", p + ".bak.20261109T153000Z.1", p + ".bak.20261109T153000Z.2"}
	for i, w := range want {
		os.WriteFile(p, []byte{byte('a' + i)}, 0o600)
		if d, err := Backup(p, now); err != nil || d != w {
			t.Fatalf("backup %d: %q %v, want %q", i+1, d, err, w)
		}
	}
	for i, w := range want {
		if b, _ := os.ReadFile(w); string(b) != string(rune('a'+i)) {
			t.Errorf("%s = %q", filepath.Base(w), b)
		}
	}
}
