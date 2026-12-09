package ghapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// PathsMax is how many changed paths one read returns per PR; a PR
// with more is never read whole.
const PathsMax = 100

// changedPathsChunk is how many PRs one request reads.
const changedPathsChunk = 10

// ChangedPaths is one PR's changed paths as one read saw them.
type ChangedPaths struct {
	// Head and Base are the commit and the base branch the paths are
	// for: a retargeted PR keeps its head and changes its diff.
	Head string
	Base string
	// Total counts every changed file, read or not.
	Total int
	// Paths are the first PathsMax changed paths.
	Paths []string
	// Renamed is set when a change is a rename: its old path is not in
	// Paths (GraphQL does not give it), so the list is not the whole
	// set of paths the change touches.
	Renamed bool
}

// Whole reports whether Paths is every path the PR touches.
func (f ChangedPaths) Whole() bool {
	return !f.Renamed && f.Total == len(f.Paths)
}

// changedPathsQuery reads PRs $x0..$x<k-1> of one repo: each one's head and
// its changed files, one alias each (q0..) under p0.
func changedPathsQuery(k int) string {
	var vars, fields strings.Builder
	for i := range k {
		fmt.Fprintf(&vars, ", $x%d: Int!", i)
		fmt.Fprintf(&fields, "    q%d: pullRequest(number: $x%d) { headRefOid baseRefName files(first: %d) { totalCount nodes { path changeType } } }\n", i, i, PathsMax)
	}
	return "query($owner: String!, $name: String!" + vars.String() + ") {\n  " + rateLimitField +
		"\n  p0: repository(owner: $owner, name: $name) {\n" + fields.String() + "  }\n}\n"
}

// ChangedPaths reads the changed paths of PRs nums in repo, changedPathsChunk to a
// request. A PR GitHub did not answer for is absent from the map; the
// first error is returned beside what was read.
func (c *GitHub) ChangedPaths(ctx context.Context, repo model.Repo, nums []int) (map[int]ChangedPaths, error) {
	out := map[int]ChangedPaths{}
	var first error
	for start := 0; start < len(nums); start += changedPathsChunk {
		chunk := nums[start:min(start+changedPathsChunk, len(nums))]
		vars := repoVars(repo)
		for i, n := range chunk {
			vars[fmt.Sprintf("x%d", i)] = n
		}
		data, errs, err := c.graphql(ctx, changedPathsQuery(len(chunk)), vars)
		if err != nil {
			if first == nil {
				first = err
			}
			if IsRateLimit(err) || ctx.Err() != nil {
				return out, first
			}
			continue
		}
		var byAlias map[string]*struct {
			HeadRefOid  string `json:"headRefOid"`
			BaseRefName string `json:"baseRefName"`
			Files       *struct {
				TotalCount int `json:"totalCount"`
				Nodes      []*struct {
					Path       string `json:"path"`
					ChangeType string `json:"changeType"`
				} `json:"nodes"`
			} `json:"files"`
		}
		if ok, err := data.get("p0", &byAlias); err != nil || !ok {
			if first == nil {
				first = &Error{Message: "repository not visible to this token"}
			}
			continue
		}
	pr:
		for i, n := range chunk {
			alias := fmt.Sprintf("q%d", i)
			p := byAlias[alias]
			if p == nil || p.Files == nil || p.HeadRefOid == "" || p.BaseRefName == "" {
				continue
			}
			// GitHub answered for this PR in part: a nulled file is a path
			// not read, and a list missing one is no list
			for _, e := range errs {
				if e.pathIs("p0", alias) {
					continue pr
				}
			}
			f := ChangedPaths{Head: p.HeadRefOid, Base: p.BaseRefName, Total: p.Files.TotalCount}
			for _, node := range p.Files.Nodes {
				if node == nil || node.Path == "" {
					continue pr
				}
				f.Paths = append(f.Paths, node.Path)
				if node.ChangeType == "RENAMED" {
					f.Renamed = true
				}
			}
			out[n] = f
		}
	}
	return out, first
}
