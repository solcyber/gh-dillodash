package workflow

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// An Actions run's number is never "#N" beside a repo: "infra#412" reads
// as an issue or a pull request, and : would open that instead.
func TestRunNumFolds(t *testing.T) {
	if got := Fold("infra", RunNum(412)); got != "infra run 412" {
		t.Errorf("fold: %q", got)
	}
	if got := Fold("infra", "#412"); got != "infra#412" {
		t.Errorf("a PR still folds as repo#N: %q", got)
	}
	if got := text.EllipRef("northwind-billing-console-v2 run 4412", 18); text.Width(got) > 18 {
		t.Errorf("clip: %q is wider than 18", got)
	}
	if got := text.EllipRef("northwind-billing-console-v2 run 4412", 18); got[len(got)-len(" run 4412"):] != " run 4412" {
		t.Errorf("the run number survives a clip: %q", got)
	}
}
