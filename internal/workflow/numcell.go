package workflow

import (
	"strconv"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// FoldRepo marks a layout with no repo column of its own, though its rows
// name a repo the dashboard would name for a PR (a view of several repos,
// or a repo other than the one reviewed): the "your turn" table, or a list
// narrow enough to drop the column. Such a row names its repo in the
// number column ("repo#N", "repo:env"), never a bare "#N". FoldOwner adds
// the owner, when the repos span owners. The dashboard sets them once a
// kind's Layout has returned; they are flags, not widths.
const (
	FoldRepo  = "repo#"
	FoldOwner = "owner/repo#"
)

// Fold is a row's number with its repo in front: "repo#N" for a number,
// "repo run N" for an Actions run (RunNum), "repo:name" for a name (an
// environment, a branch).
func Fold(repo, num string) string {
	if repo == "" {
		return num
	}
	if strings.HasPrefix(num, "#") {
		return repo + num
	}
	if strings.HasPrefix(num, runWord) {
		return repo + " " + num
	}
	return repo + ":" + num
}

const runWord = "run "

// RunNum is an Actions run's number as a row shows it, "run 412": a run
// number is not an issue's or a pull request's, so it never reads as
// "#412" (or "infra#412").
func RunNum(n int) string { return runWord + strconv.Itoa(n) }

// NumCell is a row's number column, padded to L["num"]: num alone beside
// the row's repo column, or Fold(repo, num) when the layout folds the
// repo in, clipped from the repo's end so the number survives.
func NumCell(L Layout, repo model.Repo, num string) string {
	w := L["num"]
	if _, ok := L[FoldRepo]; ok && repo.Name != "" {
		name := repo.Name
		if _, ok := L[FoldOwner]; ok {
			name = repo.String()
		}
		return text.Pad(text.EllipRef(Fold(name, num), w), w)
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
