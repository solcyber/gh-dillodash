package fx

import (
	"testing"
)

// stopClock makes Now answer *at for the rest of the test.
func stopClock(t *testing.T, at *float64) {
	t.Helper()
	was, motion := Now, Motion
	Now = func() float64 { return *at }
	t.Cleanup(func() { Now, Motion = was, motion })
}

// An effect plays from Start for its seconds: Elapsed and T follow the
// clock, and T ends it once it is over.
func TestEffectPlaysAndExpires(t *testing.T) {
	now := 100.0
	stopClock(t, &now)
	Motion = "full"
	f := New()
	if f.Active() {
		t.Fatal("a new set plays nothing")
	}
	f.Start("wipe", 2, nil)
	if !f.Active() {
		t.Fatal("a started effect is active")
	}
	if d := f.Data("wipe"); d == nil || len(d) != 0 {
		t.Errorf("nil data is an empty map: %v", d)
	}
	now = 101
	if e, ok := f.Elapsed("wipe"); !ok || e != 1 {
		t.Errorf("Elapsed = %v, %v", e, ok)
	}
	if p, ok := f.T("wipe"); !ok || p != 0.5 {
		t.Errorf("T halfway = %v, %v", p, ok)
	}
	now = 102
	if _, ok := f.T("wipe"); ok {
		t.Error("T at its length is over")
	}
	if _, ok := f.Elapsed("wipe"); ok {
		t.Error("T ended the effect: Elapsed no longer sees it")
	}
	if f.Active() {
		t.Error("nothing plays after the only effect ended")
	}
}

// A clock that steps back before an effect's start reads as its start,
// never a negative progress.
func TestEffectTNeverNegative(t *testing.T) {
	now := 10.0
	stopClock(t, &now)
	Motion = "full"
	f := New()
	f.Start("pop", 1, nil)
	now = 9.5
	if p, ok := f.T("pop"); !ok || p != 0 {
		t.Errorf("T before the start = %v, %v", p, ok)
	}
}

// Active drops every effect whose time is up, and only those.
func TestActiveExpiresOnlyWhatIsOver(t *testing.T) {
	now := 0.0
	stopClock(t, &now)
	Motion = "full"
	f := New()
	f.Start("short", 1, nil)
	f.Start("long", 5, nil)
	now = 1
	if !f.Active() {
		t.Fatal("the long effect still plays")
	}
	if _, ok := f.Elapsed("short"); ok {
		t.Error("the short effect outlived its second")
	}
	if _, ok := f.Elapsed("long"); !ok {
		t.Error("the long effect was dropped early")
	}
	now = 5
	if f.Active() {
		t.Error("both are over")
	}
}

func TestStopAndStopAll(t *testing.T) {
	now := 0.0
	stopClock(t, &now)
	Motion = "full"
	f := New()
	f.Start("a", 9, nil)
	f.Start("b", 9, nil)
	f.Stop("a")
	if _, ok := f.Elapsed("a"); ok {
		t.Error("Stop left the effect")
	}
	if _, ok := f.Elapsed("b"); !ok {
		t.Error("Stop took the other effect too")
	}
	f.Stop("never started") // a no-op
	f.StopAll()
	if f.Active() {
		t.Error("StopAll left an effect")
	}
}

// Restarting an effect stamps it again from now.
func TestRestartRestamps(t *testing.T) {
	now := 0.0
	stopClock(t, &now)
	Motion = "full"
	f := New()
	f.Start("shake", 1, map[string]any{"n": 1})
	now = 0.9
	f.Start("shake", 1, map[string]any{"n": 2})
	now = 1.5
	if p, ok := f.T("shake"); !ok || p < 0.59 || p > 0.61 {
		t.Errorf("T after a restart = %v, %v", p, ok)
	}
	if f.Int("shake", "n", 0) != 2 {
		t.Error("the restart's data replaced the first's")
	}
}

// With motion off, Start is a no-op: nothing plays and nothing waits.
func TestMotionOffStartsNothing(t *testing.T) {
	now := 0.0
	stopClock(t, &now)
	Motion = "off"
	f := New()
	f.Start("confetti", 1, map[string]any{"seed": uint64(7)})
	if f.Active() {
		t.Error("motion off: an effect plays")
	}
	if _, ok := f.T("confetti"); ok {
		t.Error("motion off: T sees the effect")
	}
	if f.Seed("confetti") != 0 {
		t.Error("motion off: data kept")
	}
}

// Int, Bool and Seed read an effect's data in the shapes callers store,
// with the default for a missing key, a dead effect or another type.
func TestEffectDataReaders(t *testing.T) {
	now := 0.0
	stopClock(t, &now)
	Motion = "full"
	f := New()
	f.Start("e", 9, map[string]any{
		"int": 3, "int64": int64(4), "float": 5.9, "str": "6",
		"yes": true, "no": "true",
	})
	for key, want := range map[string]int{"int": 3, "int64": 4, "float": 5, "str": -1, "missing": -1} {
		if got := f.Int("e", key, -1); got != want {
			t.Errorf("Int(%s) = %d, want %d", key, got, want)
		}
	}
	if f.Int("gone", "int", 42) != 42 {
		t.Error("Int on a dead effect is the default")
	}
	if !f.Bool("e", "yes") || f.Bool("e", "no") || f.Bool("e", "missing") || f.Bool("gone", "yes") {
		t.Error("Bool reads only a real true")
	}
	for _, c := range []struct {
		v    any
		want uint64
	}{{uint64(9), 9}, {10, 10}, {int64(11), 11}, {"12", 0}, {nil, 0}} {
		f.Start("s", 9, map[string]any{"seed": c.v})
		if got := f.Seed("s"); got != c.want {
			t.Errorf("Seed(%v) = %d, want %d", c.v, got, c.want)
		}
	}
	if f.Seed("gone") != 0 {
		t.Error("Seed on a dead effect is 0")
	}
}
