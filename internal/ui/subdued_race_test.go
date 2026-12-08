package ui

import (
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/deploys"
)

// TestSubduedToggleWhileFormatting: z flips subdued mode on the UI
// goroutine while an action or the refresh worker formats a run's age
// (deploys.FmtSecs); under -race the two must not race.
func TestSubduedToggleWhileFormatting(t *testing.T) {
	t.Cleanup(func() { SetSubdued(false) })
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 500 {
			SetSubdued(i%2 == 0)
		}
	}()
	go func() {
		defer wg.Done()
		for range 500 {
			if got := deploys.FmtSecs(30 * time.Second); got != "30s" && got != "<1m" {
				t.Errorf("FmtSecs = %q", got)
				return
			}
		}
	}()
	wg.Wait()
}
