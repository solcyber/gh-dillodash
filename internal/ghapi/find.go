package ghapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// Kinds FindNumber reports.
const (
	FoundPR    = "pr"
	FoundIssue = "issue"
)

// FindNumber says what #number is in each repo, in one aliased GraphQL
// request (issueOrPullRequest per repo): FoundPR, FoundIssue, or "" when
// the repo has no such number. A repo the token cannot see is left out
// of the map, so the caller can say which it could not look in.
func (c *GitHub) FindNumber(ctx context.Context, repos []model.Repo, number int) (map[model.Repo]string, error) {
	out := make(map[model.Repo]string, len(repos))
	if len(repos) == 0 {
		return out, nil
	}
	vars := map[string]any{"num": number}
	for i, r := range repos {
		vars[fmt.Sprintf("o%d", i)] = r.Owner
		vars[fmt.Sprintf("n%d", i)] = r.Name
	}
	data, _, err := c.graphql(ctx, findQuery(len(repos)), vars)
	if err != nil {
		return nil, err
	}
	for i, r := range repos {
		var node struct {
			Item *struct {
				Typename string `json:"__typename"`
			} `json:"issueOrPullRequest"`
		}
		ok, err := data.get(fmt.Sprintf("r%d", i), &node)
		if err != nil {
			return nil, &Error{Message: "bad response: " + err.Error()}
		}
		if !ok {
			continue // not visible to this token
		}
		out[r] = foundKind(node.Item)
	}
	return out, nil
}

func foundKind(item *struct {
	Typename string `json:"__typename"`
}) string {
	if item == nil {
		return ""
	}
	switch item.Typename {
	case "PullRequest":
		return FoundPR
	case "Issue":
		return FoundIssue
	}
	return ""
}

// findQuery is FindNumber's GraphQL text for n repos: aliases r0..r(n-1)
// and the number in $num.
func findQuery(n int) string {
	q := aliasedQuery(n, "r", "{ issueOrPullRequest(number: $num) { __typename } }")
	return strings.Replace(q, ") {", ", $num: Int!) {", 1)
}
