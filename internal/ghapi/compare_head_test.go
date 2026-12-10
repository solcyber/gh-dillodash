package ghapi

import "testing"

// HeadSHA is the head's tip when the compare shows it: the merge base
// when nothing is ahead, the one listed commit no other has as a parent
// when every commit ahead is listed, else unknown.
func TestCompareHeadSHA(t *testing.T) {
	c := func(sha string, parents ...string) CompareCommit { return CompareCommit{SHA: sha, Parents: parents} }
	for _, tc := range []struct {
		name string
		cmp  CompareResult
		want string
	}{
		{"not ahead", CompareResult{AheadBy: 0, MergeBaseSHA: "m", BaseSHA: "b"}, "m"},
		{"a line", CompareResult{AheadBy: 3, Commits: []CompareCommit{c("x", "m"), c("y", "x"), c("z", "y")}}, "z"},
		{"listed out of order", CompareResult{AheadBy: 2, Commits: []CompareCommit{c("z", "x", "q"), c("x", "m")}}, "z"},
		{"cut short", CompareResult{AheadBy: 300, Commits: []CompareCommit{c("x", "m")}}, ""},
		{"two tips", CompareResult{AheadBy: 2, Commits: []CompareCommit{c("x", "m"), c("y", "m")}}, ""},
	} {
		if got := tc.cmp.HeadSHA(); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
