package clocktest

import (
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
)

var t0 = time.Date(2026, 10, 28, 3, 0, 0, 0, time.UTC)

func TestFreezeSetAdvance(t *testing.T) {
	c := Freeze(t, t0)
	if got := clock.Now(); !got.Equal(t0) {
		t.Fatalf("frozen: %v", got)
	}
	c.Advance(90 * time.Second)
	if got := clock.Now(); !got.Equal(t0.Add(90 * time.Second)) {
		t.Errorf("advanced: %v", got)
	}
	c.Set(t0.Add(-time.Hour))
	if got := clock.Now(); !got.Equal(t0.Add(-time.Hour)) {
		t.Errorf("set: %v", got)
	}
}

func TestFreezeKeepsTheLocation(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 28, 23, 0, 0, 0, ny)
	Freeze(t, at)
	if got := clock.Now(); got.Location() != ny || !got.Equal(at) {
		t.Errorf("got %v", got)
	}
}

// The clock from before the first Freeze comes back when the test ends,
// however many times it froze.
func TestFreezeRestores(t *testing.T) {
	t.Run("inner", func(t *testing.T) {
		Freeze(t, t0)
		Freeze(t, t0.Add(time.Hour))
		if got := clock.Now(); !got.Equal(t0.Add(time.Hour)) {
			t.Errorf("second freeze: %v", got)
		}
	})
	if d := time.Since(clock.Now()); d < -time.Minute || d > time.Minute {
		t.Errorf("the fake outlived its test: clock.Now is %v off the real clock", d)
	}
}

// A goroutine may read the clock while the test moves it (go test -race).
func TestConcurrentReads(t *testing.T) {
	c := Freeze(t, t0)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = clock.Now()
		}
	}()
	for i := 0; i < 100; i++ {
		c.Advance(time.Second)
	}
	wg.Wait()
	if got := c.Now(); !got.Equal(t0.Add(100 * time.Second)) {
		t.Errorf("got %v", got)
	}
}
