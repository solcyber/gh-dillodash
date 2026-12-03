package ghapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// requestedWhose are the searches a requested repo is read through: a PR
// is listed when my review is requested (directly or through a team), I
// reviewed it (so an approval of mine that went stale still shows), or I
// opened it.
var requestedWhose = []string{"review-requested:@me", "reviewed-by:@me", "author:@me"}

// requestedQueryMax keeps one search's text under GitHub's 256-character
// limit; more repos split into more searches in the same request.
const requestedQueryMax = 200

// requestedFirst is one search's page; a PR past it is noted, not read.
const requestedFirst = 50

// requestedSearches is the search text for each alias: every group of
// repos (each group's qualifiers under requestedQueryMax) times each of
// requestedWhose.
func requestedSearches(repos []model.Repo) []string {
	return repoSearches(repos, requestedWhose)
}

// repoSearches is the search text for each group of repos (each group's
// qualifiers under requestedQueryMax) times each of whose.
func repoSearches(repos []model.Repo, whose []string) []string {
	var groups []string
	cur := ""
	for _, r := range repos {
		q := "repo:" + r.String()
		if cur != "" && len(cur)+1+len(q) > requestedQueryMax-60 {
			groups = append(groups, cur)
			cur = ""
		}
		if cur != "" {
			cur += " "
		}
		cur += q
	}
	if cur != "" {
		groups = append(groups, cur)
	}
	var out []string
	for _, g := range groups {
		for _, w := range whose {
			out = append(out, "is:pr is:open archived:false "+w+" "+g)
		}
	}
	return out
}

// requestedQuery is the GraphQL text for n searches: aliases s0..s(n-1),
// each with its own $q%d.
func requestedQuery(n int) string {
	var decl, aliases strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			decl.WriteString(", ")
		}
		fmt.Fprintf(&decl, "$q%d: String!", i)
		fmt.Fprintf(&aliases, "\n  s%d: search(query: $q%d, type: ISSUE, first: %d) {\n    issueCount\n    nodes { ... on PullRequest { ...ListPR repository { nameWithOwner } } }\n  }", i, i, requestedFirst)
	}
	return "query(" + decl.String() + ") {\n  " + rateLimitField + aliases.String() + "\n}\n" + listPRFragment
}

type requestedSearch struct {
	IssueCount int               `json:"issueCount"`
	Nodes      []json.RawMessage `json:"nodes"`
}

// ListRequested reads the open PRs of repos that ask for my review, that
// I reviewed, or that I opened: one request of aliased searches, de-duped.
// A search that fails is a note; the call fails only when the request
// does.
func (c *GitHub) ListRequested(ctx context.Context, repos []model.Repo) (ListResult, error) {
	return c.listSearches(ctx, repos, requestedSearches(repos), "requested repos")
}

// orgSearches is the search text for each org times each of
// requestedWhose.
func orgSearches(orgs []string) []string {
	var out []string
	for _, o := range orgs {
		for _, w := range requestedWhose {
			out = append(out, "is:pr is:open archived:false "+w+" org:"+o)
		}
	}
	return out
}

// ListRequestedOrgs reads the same PRs as ListRequested across whole
// organizations (`[reviews] requested_orgs`), whichever repo they are
// in, so a repo that starts asking for a review needs no config change.
// PRs of the skip repos are left out: something else already reads
// those in full.
func (c *GitHub) ListRequestedOrgs(ctx context.Context, orgs []string, skip []model.Repo) (ListResult, error) {
	if len(orgs) == 0 {
		return ListResult{}, nil
	}
	skipped := map[string]bool{}
	for _, r := range skip {
		skipped[strings.ToLower(r.String())] = true
	}
	owners := map[string]bool{}
	for _, o := range orgs {
		owners[strings.ToLower(o)] = true
	}
	keep := func(nameWithOwner string) (model.Repo, bool) {
		r, ok := model.ParseRepo(nameWithOwner)
		if !ok || skipped[strings.ToLower(nameWithOwner)] || !owners[strings.ToLower(r.Owner)] {
			return model.Repo{}, false
		}
		return r, true
	}
	return c.runSearches(ctx, orgSearches(orgs), "requested orgs", keep)
}

// ListOpenInto reads every open, non-draft PR into base in repos (the
// promote workflow's first_tier_reviews = "open"): PRs only, de-duped.
func (c *GitHub) ListOpenInto(ctx context.Context, repos []model.Repo, base string) (ListResult, error) {
	return c.listSearches(ctx, repos, repoSearches(repos, []string{"draft:false base:" + base}), "open "+base+" PRs")
}

// listSearches runs searches in one request of aliases and keeps the PRs
// of repos; what names them in notes.
func (c *GitHub) listSearches(ctx context.Context, repos []model.Repo, searches []string, what string) (ListResult, error) {
	if len(repos) == 0 {
		return ListResult{}, nil
	}
	want := map[string]model.Repo{}
	for _, r := range repos {
		want[strings.ToLower(r.String())] = r
	}
	return c.runSearches(ctx, searches, what, func(nameWithOwner string) (model.Repo, bool) {
		r, ok := want[strings.ToLower(nameWithOwner)]
		return r, ok // search never strays, but a renamed repo could
	})
}

// runSearches runs searches in one request of aliases; keep says which
// repo a result belongs to, or drops it.
func (c *GitHub) runSearches(ctx context.Context, searches []string, what string, keep func(nameWithOwner string) (model.Repo, bool)) (ListResult, error) {
	var out ListResult
	vars := make(map[string]any, len(searches))
	for i, q := range searches {
		vars[fmt.Sprintf("q%d", i)] = q
	}
	data, errs, err := c.graphql(ctx, requestedQuery(len(searches)), vars)
	if err != nil {
		return out, err
	}
	seen := map[model.Ident]bool{}
	for i := range searches {
		alias := fmt.Sprintf("s%d", i)
		var s requestedSearch
		ok, err := data.get(alias, &s)
		if err != nil || !ok {
			msg := "no answer"
			if err != nil {
				msg = err.Error()
			}
			for _, e := range errs {
				if e.pathIs(alias) && e.Message != "" {
					msg = e.Message
					break
				}
			}
			out.Partial = true
			out.Notes = append(out.Notes, what+": a search failed ("+msg+")")
			continue
		}
		for _, raw := range s.Nodes {
			var where struct {
				Repository struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"repository"`
			}
			var pr model.PR
			if json.Unmarshal(raw, &where) != nil || json.Unmarshal(raw, &pr) != nil || pr.Number == 0 {
				continue
			}
			repo, ok := keep(where.Repository.NameWithOwner)
			if !ok {
				continue
			}
			pr.Repo = repo
			if seen[pr.Ident()] {
				continue
			}
			seen[pr.Ident()] = true
			p := pr
			out.PRs = append(out.PRs, &p)
		}
		if s.IssueCount > len(s.Nodes) {
			out.Capped = true
			out.Notes = append(out.Notes, fmt.Sprintf("%s: showing %d of %d PRs for %q", what, len(s.Nodes), s.IssueCount, strings.Fields(searches[i])[3]))
		}
	}
	return out, nil
}
