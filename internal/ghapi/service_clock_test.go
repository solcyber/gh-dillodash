package ghapi

import (
	"sync/atomic"
	"testing"
	"time"
)

// serviceClock stands in for the wall clock timeServed measures with: it
// moves only when a test handler says GitHub took a while, so "slow" is
// what the test says it is, never how busy the machine running it is.
type serviceClock struct{ off atomic.Int64 }

// on makes c measure with s.
func (s *serviceClock) on(c *GitHub) {
	base := time.Date(2026, 10, 21, 15, 0, 0, 0, time.UTC)
	c.serviceNow = func() time.Time { return base.Add(time.Duration(s.off.Load())) }
}

// take is GitHub taking d over an answer.
func (s *serviceClock) take(d time.Duration) { s.off.Add(int64(d)) }

func TestServiceClockMeasuresWhatATestSays(t *testing.T) {
	var s serviceClock
	c := &GitHub{}
	s.on(c)
	a := c.serviceNow()
	s.take(80 * time.Millisecond)
	if d := c.serviceNow().Sub(a); d != 80*time.Millisecond {
		t.Errorf("took %v", d)
	}
}
