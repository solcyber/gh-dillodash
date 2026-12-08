package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWindowsSwapMovesABusyPrevAside: on Windows the .prev a dashboard
// still runs (started before the last update) can be neither deleted
// nor renamed onto, so the swap failed. A non-empty directory plays it
// here: os.Remove refuses it and a rename onto it fails, while a rename
// of it succeeds, as Windows allows for a running binary. It moves
// aside to a name of its own, a second one to the next name.
func TestWindowsSwapMovesABusyPrevAside(t *testing.T) {
	was := goos
	goos = func() string { return "windows" }
	t.Cleanup(func() { goos = was })
	dir := t.TempDir()
	path := filepath.Join(dir, "gh-dillodash.exe")
	prev := path + ".prev"
	busy := func() {
		os.RemoveAll(prev)
		if err := os.MkdirAll(prev, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(prev, "running"), "x", 0o600)
	}
	write(t, path, "v1", 0o755)
	for i, want := range []string{".old", ".old2"} {
		busy()
		tmp := filepath.Join(dir, ".dillodash-new")
		write(t, tmp, "v"+string(rune('2'+i)), 0o755)
		if err := swapIn(tmp, path); err != nil {
			t.Fatalf("swap %d: %v", i+1, err)
		}
		if st, err := os.Stat(prev + want); err != nil || !st.IsDir() {
			t.Errorf("swap %d: the busy .prev is not at %s: %v", i+1, filepath.Base(prev+want), err)
		}
		if read(t, path) != "v"+string(rune('2'+i)) || read(t, prev) != "v"+string(rune('1'+i)) {
			t.Errorf("swap %d: %q, prev %q", i+1, read(t, path), read(t, prev))
		}
	}
}
