package releasepr

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestHelpSaysWhatAReallyDoes: the help's A line follows the config (the
// window queues only where approvals queue; the set only with
// set_approve), and the legend shows the lane's chips only with
// server_lane.
func TestHelpSaysWhatAReallyDoes(t *testing.T) {
	w, _ := newWF(t, true)
	w.cfg.ApprovalQueuesForWindow = true
	if h := w.approveHelp(); !strings.Contains(h, "queues it for the window") || strings.Contains(h, "whole set") {
		t.Errorf("queues, no set: %q", h)
	}
	w.cfg.ApprovalQueuesForWindow = false
	if h := w.approveHelp(); strings.Contains(h, "queues") || !strings.Contains(h, "M merges it") {
		t.Errorf("no queue: %q", h)
	}
	w.cfg.SetApprove, w.cfg.ServerLane = true, true
	if h := w.approveHelp(); !strings.Contains(h, "the whole set first") || !strings.Contains(h, "for all, in lane order") {
		t.Errorf("set + lane: %q", h)
	}
	legend := func() string {
		var b strings.Builder
		for _, r := range w.LegendRows() {
			b.WriteString(text.SegsText(r) + "\n")
		}
		return b.String()
	}
	if l := legend(); !strings.Contains(l, "queued in lane") || !strings.Contains(l, "held · A") {
		t.Errorf("server_lane legend lacks the lane chips:\n%s", l)
	}
	w.cfg.ServerLane = false
	if l := legend(); strings.Contains(l, "queued in lane") {
		t.Errorf("no server_lane, yet the lane chips:\n%s", l)
	}
}
