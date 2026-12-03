package text

import "testing"

// TestEllipRef: a reference clipped to fit keeps its number (or name)
// whole and loses the end of its repo, never the number.
func TestEllipRef(t *testing.T) {
	for _, tc := range []struct {
		in   string
		cols int
		want string
	}{
		{"web-portal#91", 20, "web-portal#91"},
		{"web-portal#91", 13, "web-portal#91"},
		{"web-portal#91", 10, "web-po…#91"},
		{"web-portal:release", 12, "web…:release"},
		{"acme/web-portal#1234", 12, "acme/w…#1234"},
		{"web-portal#91", 4, "…#91"},      // no room for the repo: the left clip
		{"no-number-here", 8, "…er-here"}, // nothing to keep whole
		{"infra:production-eu-west-1", 20, "infra:production-eu…"},
		{"web-portal:prod:eu", 14, "web-p…:prod:eu"}, // split at the first separator
		{"acme/web-portal#91", 12, "acme/web…#91"},
	} {
		if got := EllipRef(tc.in, tc.cols); got != tc.want {
			t.Errorf("EllipRef(%q, %d) = %q, want %q", tc.in, tc.cols, got, tc.want)
		}
		if got := EllipRef(tc.in, tc.cols); Width(got) > tc.cols {
			t.Errorf("EllipRef(%q, %d) = %q is %d cells", tc.in, tc.cols, got, Width(got))
		}
	}
}
