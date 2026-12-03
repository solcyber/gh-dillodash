package main

import (
	"strings"
	"testing"
)

// TestGridNeverShortensATitle: lining a section up cut titles at wide
// sizes ("…the warehouse…" at 160 columns, "…01-netwo…" at 100) and left
// a run of blank cells before a cut title at 80. A row joins its
// section's grid only while its title still fits whole.
func TestGridNeverShortensATitle(t *testing.T) {
	for _, tc := range []struct {
		s     shot
		w, h  int
		whole []string
	}{
		{day, 160, 40, []string{"widen the deploy role to the warehouse functions", "waiting for store review", "deploy tier=prod · v2026.10.28"}},
		{day, 140, 40, []string{"widen the deploy role to the warehouse functions", "deploy tier=stg · v2026.10.29"}},
		{agent, 100, 30, []string{"first applies: 00-baseline and 01-network"}},
	} {
		lines := screen(t, tc.s, tc.w, tc.h)
		for _, want := range tc.whole {
			if _, l := find(lines, want); l == "" {
				t.Errorf("%dx%d: %q is cut%s", tc.w, tc.h, want, dump(lines))
			}
		}
	}
	lines := screen(t, day, 80, 24)
	_, l := find(lines, "infra#41 ")
	if strings.Contains(l, "infra#41"+strings.Repeat(" ", 12)) {
		t.Errorf("80 columns: blank cells before a cut title: %q", l)
	}
}

// TestTurnChipShowsWhole: at 60 columns the release's chip in "your
// turn" ended "needs approv…" because the row's trailing blanks counted
// against its room; it shows whole, both caps.
func TestTurnChipShowsWhole(t *testing.T) {
	lines := screen(t, day, 60, 20)
	if _, l := find(lines, "#91"); !strings.Contains(l, "▐needs approval▌") {
		t.Errorf("%q%s", l, dump(lines))
	}
}
