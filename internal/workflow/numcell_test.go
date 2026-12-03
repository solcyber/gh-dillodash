package workflow

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestNumCell: beside a repo column the number stands alone; a layout
// that folds the repo in names it, clipped in the repo, never the number.
func TestNumCell(t *testing.T) {
	for _, tc := range []struct {
		L    Layout
		repo string
		num  string
		want string
	}{
		{Layout{"num": 6, "repo": 10}, "web-portal", "#91", "#91   "},
		{Layout{"num": 14, FoldRepo: 0}, "web-portal", "#91", "web-portal#91 "},
		{Layout{"num": 10, FoldRepo: 0}, "web-portal", "#91", "web-po…#91"},
		{Layout{"num": 18, FoldRepo: 0}, "web-portal", "release", "web-portal:release"},
		{Layout{"num": 6, FoldRepo: 0}, "", "#91", "#91   "}, // no repo to name
		{Layout{"num": 20, FoldRepo: 0, FoldOwner: 0}, "web-portal", "#91", "acme/web-portal#91  "},
	} {
		if got := NumCell(tc.L, model.Repo{Owner: "acme", Name: tc.repo}, tc.num); got != tc.want {
			t.Errorf("NumCell(%v, %q, %q) = %q, want %q", tc.L, tc.repo, tc.num, got, tc.want)
		}
	}
}

func TestRepoCap(t *testing.T) {
	if RepoCap(200) != 32 || RepoCap(160) != 32 || RepoCap(159) != 24 || RepoCap(80) != 24 {
		t.Errorf("RepoCap: %d %d %d %d", RepoCap(200), RepoCap(160), RepoCap(159), RepoCap(80))
	}
}
