package maintenancewindow

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
)

// TestStripStartInTheSpringForwardGap: a window from 02:30 to 03:15 on
// the night the clocks skip 02:00-03:00 starts after its end (the start
// moves forward by the gap, the end does not). That night's strip is not
// drawn, rather than drawn as a window a day long; a night later, it is.
func TestStripStartInTheSpringForwardGap(t *testing.T) {
	cfg := testCfg()
	cfg.MaintenanceWindow.Start = clock.HM{H: 2, M: 30}
	cfg.MaintenanceWindow.End = clock.HM{H: 3, M: 15}
	_, w := newApp(cfg)
	mw := cfg.MaintenanceWindow
	night := func(n string) (*Night, time.Time) {
		start, _ := WallToUTC(n, mw.Start, mw)
		f := false
		return &Night{Issue: 1, Phase: "running", Items: []Item{{PR: 1, Flag: "scheduled",
			StartUTC: start.UTC().Format(time.RFC3339), Status: "scheduled", Final: &f}}}, start
	}
	gap, at := night("2027-03-14")
	if segs := w.stripSegs(gap, "2027-03-14", at, 60); segs != nil {
		t.Errorf("the gap night drew a strip: %q", segsText(segs))
	}
	later, at := night("2027-03-21")
	if segs := w.stripSegs(later, "2027-03-21", at, 60); segs == nil {
		t.Error("an ordinary night drew nothing")
	}
}
