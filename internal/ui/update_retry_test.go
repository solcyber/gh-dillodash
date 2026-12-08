package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/selfupdate"
)

// TestFailedDownloadIsRetriedABoundedNumberOfTimes: a download that
// keeps failing (an asset over the size bound fails the same way every
// time) is retried at the next checks, but not forever.
func TestFailedDownloadIsRetriedABoundedNumberOfTimes(t *testing.T) {
	h, u := staleHarness(t, "v1.5.4")
	h.m.cfg.Update.Auto = true
	u.installErr = fmt.Errorf("%w: linux-amd64: the asset is larger than 268435456 bytes", selfupdate.ErrDownload)
	h.load()
	for range 8 {
		h.m.mu.Lock()
		h.m.checkBuild(false)
		h.m.mu.Unlock()
		h.pump()
	}
	if u.installs != 3 {
		t.Errorf("downloads of one failing release = %d, want 3", u.installs)
	}
	if !strings.Contains(h.m.installErr, "not again for this release") {
		t.Errorf("the last failure does not say it stops: %q", h.m.installErr)
	}
	// a newer release is tried afresh
	u.latest = "v1.5.5"
	h.m.mu.Lock()
	h.m.checkBuild(false)
	h.m.mu.Unlock()
	h.pump()
	if u.installs != 4 {
		t.Errorf("a newer release was not tried: installs = %d", u.installs)
	}
}
