package workflow

import (
	"strings"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// FoldRepo marks a layout with no repo column of its own, though its rows
// have a repo: the "your turn" table, or a list narrow enough to drop the
// column. Such a row names its repo in the number column ("repo#N",
// "repo:env") so it never shows a bare "#N" in a view of several repos.
// The dashboard sets it once a kind's Layout has returned; it is a flag,
// not a width.
const FoldRepo = "repo#"

// Fold is a row's number with its repo in front: "repo#N" for a number,
// "repo:name" for a name (an environment, a branch).
func Fold(repo, num string) string {
	if repo == "" {
		return num
	}
	if strings.HasPrefix(num, "#") {
		return repo + num
	}
	return repo + ":" + num
}

// NumCell is a row's number column, padded to L["num"]: num alone beside
// the row's repo column, or Fold(repo, num) when the layout folds the
// repo in, clipped from the repo's end so the number survives.
func NumCell(L Layout, repo, num string) string {
	w := L["num"]
	if _, ok := L[FoldRepo]; ok && repo != "" {
		return text.Pad(text.EllipRef(Fold(repo, num), w), w)
	}
	return text.Pad(text.Ellip(num, w), w)
}

// RepoCap is the widest a repo column grows on a list width cells wide:
// 32 on a wide screen, where a long repo name (a product's name and its
// generation) has the room to show whole, 24 below 160 columns, where
// the title needs it more.
func RepoCap(width int) int {
	if width >= 160 {
		return 32
	}
	return 24
}
