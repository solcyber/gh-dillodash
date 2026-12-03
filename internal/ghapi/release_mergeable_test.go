package ghapi

import (
	"regexp"
	"testing"
)

// TestReleaseQueryReadsMergeable: a release row carries GitHub's
// mergeable, so a release that conflicts with its base reads blocked
// before NOW.
func TestReleaseQueryReadsMergeable(t *testing.T) {
	if !regexp.MustCompile(`\bmergeable\b`).MatchString(releaseQuery) {
		t.Error("the release query does not read mergeable")
	}
}
