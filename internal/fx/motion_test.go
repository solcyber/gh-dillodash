package fx

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
)

func TestCountdownSinceSecs(t *testing.T) {
	t.Cleanup(func() { SetSubdued(false) })
	for _, c := range []struct {
		subdued bool
		got     string
		want    string
	}{
		{false, Countdown(0), "0:00"},
		{false, Countdown(-5 * time.Second), "0:00"},
		{false, Countdown(9 * time.Second), "0:09"},
		{false, Countdown(61 * time.Second), "1:01"},
		{false, Countdown(75*time.Minute + 3*time.Second), "75:03"},
		{false, Since(0), "0:00"},
		{false, Since(-time.Minute), "0:00"},
		{false, Since(3*time.Minute + 42*time.Second), "3:42"},
		{false, Secs(42), "42s"},
		{false, Secs(0), "0s"},
	} {
		if c.got != c.want {
			t.Errorf("plain: %q, want %q", c.got, c.want)
		}
	}
	SetSubdued(true)
	if !Subdued() {
		t.Fatal("SetSubdued(true) did not take")
	}
	for _, c := range []struct{ got, want string }{
		{Countdown(0), "0m"},
		{Countdown(-time.Minute), "0m"},
		{Countdown(time.Second), "1m"},                           // up: a minute is left until it is not
		{Countdown(60 * time.Second), "1m"},                      // exactly a minute
		{Countdown(60*time.Second + 400*time.Microsecond), "1m"}, // a hair over still reads 1m
		{Countdown(61 * time.Second), "2m"},
		{Since(59 * time.Second), "0m"}, // down: a minute has passed only once it has
		{Since(60 * time.Second), "1m"},
		{Since(3*time.Minute + 42*time.Second), "3m"},
		{Secs(0), "0m"},
		{Secs(-3), "0m"},
		{Secs(1), "1m"},
		{Secs(60), "1m"},
		{Secs(61), "2m"},
	} {
		if c.got != c.want {
			t.Errorf("subdued: %q, want %q", c.got, c.want)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// The easings run 0 -> 1 over 0..1, clamp outside it, and have their
// shape: EaseOut is ahead of linear, EaseInOut symmetric about the
// middle, EaseOutBack overshoots before it settles.
func TestEasings(t *testing.T) {
	for name, f := range map[string]func(float64) float64{"EaseOut": EaseOut, "EaseInOut": EaseInOut, "EaseOutBack": EaseOutBack} {
		if !near(f(0), 0) || !near(f(1), 1) {
			t.Errorf("%s: f(0)=%v f(1)=%v", name, f(0), f(1))
		}
		if !near(f(-3), f(0)) || !near(f(7), f(1)) {
			t.Errorf("%s does not clamp: f(-3)=%v f(7)=%v", name, f(-3), f(7))
		}
	}
	for x := 0.05; x < 1; x += 0.05 {
		if EaseOut(x) <= x {
			t.Errorf("EaseOut(%v) = %v is not ahead of linear", x, EaseOut(x))
		}
		if !near(EaseInOut(x)+EaseInOut(1-x), 1) {
			t.Errorf("EaseInOut is not symmetric at %v", x)
		}
	}
	if !near(EaseInOut(0.5), 0.5) || EaseInOut(0.25) >= 0.25 {
		t.Errorf("EaseInOut: slow in, through the middle at half: %v %v", EaseInOut(0.25), EaseInOut(0.5))
	}
	peak := 0.0
	for x := 0.0; x <= 1; x += 0.01 {
		peak = math.Max(peak, EaseOutBack(x))
	}
	if peak < 1.05 || peak > 1.15 {
		t.Errorf("EaseOutBack peaks at %v, want about 1.1", peak)
	}
	if Clamp01(-0.5) != 0 || Clamp01(0.3) != 0.3 || Clamp01(2) != 1 {
		t.Error("Clamp01")
	}
}

func TestWaveTriShake(t *testing.T) {
	now := 0.0
	stopClock(t, &now)
	for _, c := range []struct{ now, period, offset, want float64 }{
		{0, 4, 0, 0}, {1, 4, 0, 0.25}, {5, 4, 0, 0.25}, {1, 4, 0.5, 0.75}, {0, 4, -0.25, 0.75},
	} {
		now = c.now
		if got := Wave(c.period, c.offset); !near(got, c.want) {
			t.Errorf("Wave(%v, %v) at %v = %v, want %v", c.period, c.offset, c.now, got, c.want)
		}
	}
	for _, c := range [][2]float64{{0, 0}, {0.25, 0.5}, {0.5, 1}, {0.75, 0.5}, {1, 0}, {-0.25, 0.5}, {1.5, 1}} {
		if got := Tri(c[0]); !near(got, c[1]) {
			t.Errorf("Tri(%v) = %v, want %v", c[0], got, c[1])
		}
	}
	var dx []int
	for i := 0; i <= 6; i++ {
		dx = append(dx, ShakeDX(float64(i)/6))
	}
	if got := dx; got[0] != 0 || got[1] != 1 || got[2] != -1 || got[6] != 0 || ShakeDX(-1) != 0 || ShakeDX(9) != 0 {
		t.Errorf("ShakeDX: %v", got)
	}
}

func segsText(segs []text.Seg) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

// A meter is exactly its width at any fraction, in either glyph set;
// with eighth blocks it shows a partial cell.
func TestMeterSegs(t *testing.T) {
	t.Cleanup(func() { glyphs.Use(glyphs.Nerd) })
	for _, set := range []glyphs.Set{glyphs.Nerd, glyphs.ASCII} {
		glyphs.Use(set)
		for _, frac := range []float64{-1, 0, 0.01, 0.33, 0.5, 0.999, 1, 2} {
			if got := text.SegsWidth(MeterSegs(frac, 10, "fill", "track")); got != 10 {
				t.Errorf("%v at %v: width %d", set, frac, got)
			}
		}
		if MeterSegs(0.5, 0, "f", "t") != nil {
			t.Errorf("%v: a zero-width meter is nothing", set)
		}
	}
	glyphs.Use(glyphs.ASCII)
	if got := segsText(MeterSegs(0.5, 4, "f", "t")); got != "##--" {
		t.Errorf("ascii half: %q", got)
	}
	glyphs.Use(glyphs.Nerd)
	segs := MeterSegs(0.55, 2, "f", "t") // 8.8 eighths: one full cell, one 1/8 (rounded to 9)
	if got := segsText(segs); got != "█▏" || segs[0].Style != "f" || segs[1].Style != "f" {
		t.Errorf("nerd partial: %q %+v", got, segs)
	}
	if got := segsText(MeterSegs(0, 3, "f", "t")); got != "░░░" {
		t.Errorf("empty: %q", got)
	}
}

// The scanner is its width, brightest where its head is.
func TestScannerSegs(t *testing.T) {
	t.Cleanup(func() { glyphs.Use(glyphs.Nerd) })
	glyphs.Use(glyphs.ASCII)
	for _, p := range []float64{0, 0.25, 0.5, 1} {
		segs := ScannerSegs(30, p)
		if got := text.SegsWidth(segs); got != 30 {
			t.Errorf("phase %v: width %d", p, got)
		}
	}
	segs := ScannerSegs(30, 0) // the head at the left edge
	if segs[0].Style != "fx.b7" || segs[len(segs)-1].Style != "rule" {
		t.Errorf("head left: %+v", segs)
	}
	segs = ScannerSegs(30, 0.5) // the head at the right edge
	if segs[0].Style != "rule" || segs[len(segs)-1].Style != "fx.b7" {
		t.Errorf("head right: %+v", segs)
	}
}

func TestRamp(t *testing.T) {
	for _, c := range []struct {
		t    float64
		want string
	}{{-1, "fx.b0"}, {0, "fx.b0"}, {0.5, "fx.b2"}, {0.99, "fx.b4"}, {1, "fx.b4"}, {3, "fx.b4"}} {
		if got := Ramp("fx.b", 5, c.t); got != c.want {
			t.Errorf("Ramp(%v) = %q, want %q", c.t, got, c.want)
		}
	}
}

// Confetti is closed form: the same seed and time draw the same cells,
// none before its delay, and they fall back down under gravity.
func TestParticles(t *testing.T) {
	if got := Particles(7, 20, 0, 10, 40, 6); len(got) != 0 {
		t.Errorf("at t=0 every particle is still waiting: %d", len(got))
	}
	a, b := Particles(7, 20, 0.5, 10, 40, 6), Particles(7, 20, 0.5, 10, 40, 6)
	if len(a) != 20 || len(a) != len(b) {
		t.Fatalf("past every delay all 20 fly: %d, %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("the same seed drew %+v and %+v", a[i], b[i])
		}
	}
	if c := Particles(8, 20, 0.5, 10, 40, 6); c[0] == a[0] && c[1] == a[1] {
		t.Error("another seed draws the same confetti")
	}
	for _, p := range Particles(7, 20, 3, 10, 40, 6) {
		if p.Y <= 10 {
			t.Errorf("after 3s a particle is still above where it started: %+v", p)
		}
	}
}

func TestLaunchPieces(t *testing.T) {
	if w := LaunchWordWidth(); w != 8*5+1+8 { // eight 5-wide letters and a 1-wide "!", one cell apart
		t.Errorf("LaunchWordWidth = %d", w)
	}
	for _, r := range LaunchWord {
		if _, ok := LaunchFont[r]; !ok {
			t.Errorf("no glyph for %q", r)
		}
	}
	bursts := LaunchBursts(3, 80, 2, 20)
	if len(bursts) != 8 || bursts[0].Start != 1.5 || bursts[0].X != 40 || bursts[0].Y != 2 {
		t.Fatalf("the first burst is the rocket at the top: %+v", bursts[:1])
	}
	for i, b := range bursts[1:] {
		if b.Start <= bursts[i].Start || b.X < 4 || b.X > 75 || b.Y < 2 || b.Y > 13 {
			t.Errorf("burst %d out of order or out of bounds: %+v", i+1, b)
		}
	}
	again := LaunchBursts(3, 80, 2, 20)
	for i := range bursts {
		if bursts[i] != again[i] {
			t.Fatal("the same seed placed the fireworks differently")
		}
	}
	if BurstCells(-0.1, 5, 5, "fx.b4", 8) != nil || BurstCells(1.4, 5, 5, "fx.b4", 8) != nil {
		t.Error("a burst draws nothing before it starts or once it is over")
	}
	for _, c := range []struct {
		t     float64
		style string
	}{{0.1, "fx.b4"}, {0.9, "fx.k4"}, {1.2, "fx.k2"}} {
		cells := BurstCells(c.t, 5, 5, "fx.b4", 8)
		if len(cells) != 8 || cells[0].Style != c.style {
			t.Errorf("at %v: %d cells, style %q, want %q", c.t, len(cells), cells[0].Style, c.style)
		}
	}
}
