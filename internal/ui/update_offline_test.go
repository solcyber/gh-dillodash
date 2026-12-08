package ui

import (
	"fmt"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/selfupdate"
)

// TestOfflineChecksAreNotTriesOfTheRelease: a laptop offline for three
// checks keeps trying the release; only failures that reached GitHub
// count toward the bound.
func TestOfflineChecksAreNotTriesOfTheRelease(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	offline := fmt.Errorf("%w: network error: no route to host", selfupdate.ErrDownload)
	for range downloadTries + 2 {
		h.m.installTried = "v9.9.9"
		h.m.applyBuildInstall(selfupdate.Result{Version: "v9.9.9", Err: offline})
	}
	if h.m.installTried != "" {
		t.Errorf("an offline check used up the release's tries (%d)", h.m.dlFails)
	}
}
