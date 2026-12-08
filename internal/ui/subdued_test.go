package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/canvas"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/theme"
)

// z subdues the dashboard and z again restores it: motion, gray, the
// still spinners and the raw-color filter all follow, and the motion
// mode it replaced comes back.
func TestZTogglesSubdued(t *testing.T) {
	h := newHarness(t)
	h.load()
	fx.Motion = "full"
	h.key('z')
	if !fx.Subdued() || fx.Motion != "off" || !theme.Gray() || !glyphs.SpinnerStill || canvas.RawFilter == nil {
		t.Fatalf("on: subdued %v motion %s gray %v still %v", fx.Subdued(), fx.Motion, theme.Gray(), glyphs.SpinnerStill)
	}
	if !strings.Contains(h.m.status, "subdued") {
		t.Errorf("the status says so: %q", h.m.status)
	}
	h.key('z')
	if fx.Subdued() || fx.Motion != "full" || theme.Gray() || glyphs.SpinnerStill || canvas.RawFilter != nil {
		t.Fatalf("off: subdued %v motion %s gray %v still %v", fx.Subdued(), fx.Motion, theme.Gray(), glyphs.SpinnerStill)
	}
	// SetSubdued twice is once: off still restores the original mode
	fx.Motion = "off"
	SetSubdued(true)
	SetSubdued(true)
	SetSubdued(false)
	if fx.Motion != "off" {
		t.Errorf("motion %s after a doubled on", fx.Motion)
	}
}

// Subdued, the clock reads to the minute and the idle loop wakes at the
// next wall minute, not every second; a spinner holds the loop at no
// fast tick, and the countdown shows minutes.
func TestSubduedClockAndWake(t *testing.T) {
	h := newHarness(t)
	h.load()
	withClock(t, h, 450_000_000) // 04:12:33.45
	wasNow := fx.Now
	t.Cleanup(func() { fx.Now = wasNow })
	now := 1000.0
	fx.Now = func() float64 { return now }
	SetSubdued(true)

	h.m.mu.Lock()
	h.m.w, h.m.h = 160, 30
	h.m.fx.Stop("splash")
	h.m.mu.Unlock()
	row0 := strings.SplitN(h.screen(), "\n", 2)[0]
	if !strings.Contains(row0, "2026-11-03 04:12 UTC  23:12 EST") || strings.Contains(row0, "04:12:33") {
		t.Errorf("the clock to the minute:\n%q", row0)
	}

	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	h.m.ambient, h.m.status = false, ""
	h.m.animating = false // a live row is TestSubduedLiveRowWake's
	h.m.loaded = true
	h.m.refreshing = false
	h.m.nextRefreshAt = now + 3600 + 26.55 // the countdown's minute turns with the clock's... nearly
	ms := h.m.tickMS()
	// the wall minute turns in 26.55 s (33.45 into it); the countdown's
	// next whole minute is 26.55 s away too
	if ms < 26_500 || ms > 26_700 {
		t.Errorf("subdued wake: %d ms, want ~26550", ms)
	}
	h.m.nextRefreshAt = now + 300 + 10 // the countdown's minute turns in 10 s
	if ms := h.m.tickMS(); ms < 9_900 || ms > 10_100 {
		t.Errorf("the countdown's minute: %d ms, want ~10000", ms)
	}
	if got := fx.Countdown(4*time.Minute + 35*time.Second); got != "5m" {
		t.Errorf("countdown %q", got)
	}
	if got := glyphs.SpinnerFrame(); got != string([]rune(glyphs.G("spinner"))[0]) {
		t.Errorf("the spinner holds its first frame: %q", got)
	}
}

func TestMinuteFormats(t *testing.T) {
	t.Cleanup(func() { fx.SetSubdued(false) })
	fx.SetSubdued(false)
	if fx.Countdown(275*time.Second) != "4:35" || fx.Since(222*time.Second) != "3:42" || fx.Secs(42) != "42s" {
		t.Error("plain: m:ss and seconds")
	}
	fx.SetSubdued(true)
	cases := map[string]string{
		fx.Countdown(275 * time.Second): "5m", fx.Countdown(240 * time.Second): "4m", fx.Countdown(0): "0m",
		fx.Since(222 * time.Second): "3m", fx.Since(30 * time.Second): "0m",
		fx.Secs(42): "1m", fx.Secs(61): "2m",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// z works over the help (which names it) and keeps the help open;
// FmtSecs stops counting seconds.
func TestZOverTheHelp(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.key('?')
	if h.m.overlay == "" {
		t.Fatal("? opens the help")
	}
	h.key('z')
	if !fx.Subdued() || h.m.overlay == "" {
		t.Errorf("z over the help: subdued %v, help %q", fx.Subdued(), h.m.overlay)
	}
	h.key('z')
	if fx.Subdued() {
		t.Error("z again: off")
	}
	SetSubdued(true)
	if got := deploys.FmtSecs(12 * time.Second); got != "<1m" {
		t.Errorf("a 12 s age, subdued: %q", got)
	}
	SetSubdued(false)
	if got := deploys.FmtSecs(12 * time.Second); got != "12s" {
		t.Errorf("a 12 s age: %q", got)
	}
}

// Subdued with a live row, the loop wakes within a few seconds (a rail's
// minute turns on its own edge), never at the spinner's 100 ms.
func TestSubduedLiveRowWake(t *testing.T) {
	h := newHarness(t)
	h.load()
	wasNow := fx.Now
	t.Cleanup(func() { fx.Now = wasNow })
	now := 1000.0
	fx.Now = func() float64 { return now }
	SetSubdued(true)
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	h.m.fx.Stop("splash")
	h.m.ambient, h.m.status, h.m.animating = false, "", true
	h.m.nextRefreshAt = now + 3600
	if ms := h.m.tickMS(); ms != subduedLiveMS {
		t.Errorf("live, subdued: %d, want %d", ms, subduedLiveMS)
	}
	// the countdown's minute turns exactly when the loop wakes for it
	h.m.loaded = true
	h.m.nextRefreshAt = now + 240.5
	if got := fx.Countdown(time.Duration((h.m.nextRefreshAt - now) * float64(time.Second))); got != "5m" {
		t.Errorf("240.5 s left: %q", got)
	}
	if got := fx.Countdown(240 * time.Second); got != "4m" {
		t.Errorf("240 s left: %q", got)
	}
}
