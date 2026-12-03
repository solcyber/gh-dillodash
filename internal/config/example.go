package config

import (
	_ "embed"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// exampleTOML is the annotated reference config. The repo-root
// config.example.toml is a verbatim copy; TestExampleMatchesRepoRoot
// keeps the two in sync (run `go test ./internal/config -update` to
// regenerate the root file from this one).
//
//go:embed example.toml
var exampleTOML string

// Example returns the full commented config.example.toml. It parses with
// no errors and no warnings.
func Example() string { return exampleTOML }

// placeholderLine is the starter config's [reviews] repos line, as
// config init writes it.
const placeholderLine = `repos = ["acme/infra"]        # required: one or more "owner/name"`

// Placeholders is the review repos that are still config init's example
// (the file still has the starter's repos line, and repos names its
// repo): a check would report them unreachable, when the fix is to name
// a real one.
func Placeholders(raw []byte, repos []model.Repo) []string {
	if !strings.Contains(string(raw), placeholderLine) {
		return nil
	}
	var out []string
	for _, r := range repos {
		if r.String() == "acme/infra" {
			out = append(out, r.String())
		}
	}
	return out
}
