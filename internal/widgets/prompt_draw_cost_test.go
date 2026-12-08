package widgets

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/canvas"
)

// TestLongPromptDrawsInLinearTime: a long pasted reason redraws every
// frame; drawing it scrolled to the end must not cost a pass over the
// text per cluster it scrolls past.
func TestLongPromptDrawsInLinearTime(t *testing.T) {
	draw := func(n int) time.Duration {
		p := NewPrompt("reason", "")
		for _, r := range strings.Repeat("a", n) {
			p.Handle(Key{Rune: r})
		}
		c := canvas.New(80, 24)
		start := time.Now()
		for range 5 {
			p.Draw(c, nil)
		}
		return time.Since(start)
	}
	small, big := draw(500), draw(4000)
	if big > 30*small+50*time.Millisecond {
		t.Errorf("8x the text drew %v against %v: not linear", big, small)
	}
}
