package clock

import (
	"testing"
	"time"
)

// TestWallClockInSpringForwardGap: 02:30 does not exist in New York on
// 2027-03-14. It moves forward to the next valid instant, 03:30 EDT, and
// is labeled as that instant; it never opens an hour early at 01:30 EST
// under a "02:30" label. Times either side of the gap are untouched.
func TestWallClockInSpringForwardGap(t *testing.T) {
	l := ny(t, "")
	day := time.Date(2027, 3, 14, 0, 0, 0, 0, l.Loc)
	for _, c := range []struct {
		hm    HM
		want  time.Time
		label string
	}{
		{HM{1, 59}, utc(2027, 3, 14, 6, 59), "01:59 EST"},
		{HM{2, 0}, utc(2027, 3, 14, 7, 0), "03:00 EDT"},
		{HM{2, 30}, utc(2027, 3, 14, 7, 30), "03:30 EDT"},
		{HM{3, 0}, utc(2027, 3, 14, 7, 0), "03:00 EDT"},
		{HM{23, 0}, utc(2027, 3, 15, 3, 0), "23:00 EDT"},
	} {
		if got := l.WallToUTC(day, c.hm); !got.Equal(c.want) {
			t.Errorf("WallToUTC(%s) = %v, want %v", c.hm, got, c.want)
		}
		if got := l.TOn(day, c.hm); got != c.label {
			t.Errorf("TOn(%s) = %q, want %q", c.hm, got, c.label)
		}
	}
	// the fall-back's repeated hour is not a gap: Go's pick stands
	fall := time.Date(2027, 11, 7, 0, 0, 0, 0, l.Loc)
	if got := l.WallToUTC(fall, HM{1, 30}); !got.Equal(utc(2027, 11, 7, 5, 30)) {
		t.Errorf("fall-back 01:30 = %v", got)
	}
	// with a label override the instant still moves
	if got := ny(t, "ET").TOn(day, HM{2, 30}); got != "03:30 ET" {
		t.Errorf("labeled: %q", got)
	}
}
