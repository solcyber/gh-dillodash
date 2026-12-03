package ghapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// ---- promotion reads ----

// PromoteSet is what the promotion view reads of one repo: the PRs merged
// into the first tier, the staging tier and production since a date, and
// the PRs open into the staging tier.
type PromoteSet struct {
	FirstMerged []*model.PR
	StageMerged []*model.PR
	StageOpen   []*model.PR
	// ProdMerged are PRs merged into production: a hotfix that carried a
	// first-tier change straight there names it, so the change is
	// released, not still waiting on the first tier.
	ProdMerged []*model.PR
	// Notes are searches that hit their page (a PR past it is not read).
	Notes []string
}

// promoteFirst is one search's page (GitHub's most); promoteMax the
// most PRs a search reads per repo, page after page; promoteSearchCap
// the most any search answers (GitHub's own limit).
const (
	promoteFirst     = 100
	promoteMax       = 200
	promoteSearchCap = 1000
)

// promoteQualMax keeps one search's repo qualifiers short enough that
// the whole text stays under GitHub's 256 characters: more repos split
// into more searches.
const promoteQualMax = 140

const promotePRFields = `number title body state isDraft createdAt mergedAt
      headRefName headRefOid baseRefName mergeable mergeStateStatus
      mergeCommit { oid } author { login }
      commits(last: 1) { nodes { commit { committedDate statusCheckRollup { state } } } }
      repository { nameWithOwner }`

// promoteSearchQuery is one search's page: the first ($after null) or
// the next. Each search is its own request so the searches run side by
// side: GitHub answers aliased searches about as slowly as it would one
// after another.
func promoteSearchQuery() string {
	return "query($q: String!, $after: String) {\n  " + rateLimitField +
		fmt.Sprintf("\n  s: search(query: $q, type: ISSUE, first: %d, after: $after) {\n    issueCount pageInfo { hasNextPage endCursor }\n    nodes { ... on PullRequest { %s } }\n  }\n}\n", promoteFirst, promotePRFields)
}

type promoteSearch struct {
	IssueCount int `json:"issueCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []json.RawMessage `json:"nodes"`
}

// PromoteQuery is one of the promote workflow's searches: the PRs into
// Base in Repos, merged since Since (Open: the open ones; Since is not
// read). Kind names the search in notes ("first", "stage", "open",
// "prod"; the fake serves PromoteSet's field by it).
type PromoteQuery struct {
	Kind  string
	Repos []model.Repo
	Base  string
	Open  bool
	// Since bounds a merged search to its day; with Exact, to the moment
	// itself (a read of what merged since the last one).
	Since time.Time
	Exact bool
}

// PromoteFound is a search's PRs by repo. Short are the repos a search
// of several repos cut short (a repo matched more PRs than came back
// for it): read them one at a time. Notes, by repo, say what a one-repo
// search left out past its promoteMax.
type PromoteFound struct {
	PRs   map[model.Repo][]*model.PR
	Short []model.Repo
	Notes map[model.Repo][]string
}

// PromoteText is the search text for q over repos (tests and the fake
// read it).
func PromoteText(q PromoteQuery, repos []model.Repo) string {
	var b strings.Builder
	for _, r := range repos {
		b.WriteString("repo:" + r.String() + " ")
	}
	if q.Open {
		fmt.Fprintf(&b, "is:pr is:open base:%s sort:updated-desc", q.Base)
		return b.String()
	}
	since := q.Since.UTC().Format("2006-01-02")
	if q.Exact {
		since = q.Since.UTC().Format("2006-01-02T15:04:05Z")
	}
	fmt.Fprintf(&b, "is:pr is:merged base:%s merged:>=%s sort:updated-desc", q.Base, since)
	return b.String()
}

// promoteGroups splits repos into searches whose qualifiers stay under
// promoteQualMax.
func promoteGroups(repos []model.Repo) [][]model.Repo {
	var out [][]model.Repo
	var cur []model.Repo
	n := 0
	for _, r := range repos {
		q := len("repo:"+r.String()) + 1
		if len(cur) > 0 && n+q > promoteQualMax {
			out = append(out, cur)
			cur, n = nil, 0
		}
		cur = append(cur, r)
		n += q
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// PromoteSearch runs q: one search for all its repos (more when their
// qualifiers would not fit one), side by side, each paging on by cursor
// until it has read every match: up to promoteMax for one repo, up to
// GitHub's 1000 for several. A search of several repos that matched more
// than came back counts each repo's matches (one request) and names in
// Short only the repos that came back short; a one-repo search notes
// what it left out. A search that fails fails the call (the view would
// otherwise say a change is where it isn't).
func (c *GitHub) PromoteSearch(ctx context.Context, q PromoteQuery) (PromoteFound, error) {
	out := PromoteFound{PRs: map[model.Repo][]*model.PR{}, Notes: map[model.Repo][]string{}}
	groups := promoteGroups(q.Repos)
	type result struct {
		prs   []*model.PR
		count int
		read  int
		short []model.Repo
		err   error
	}
	results := make([]result, len(groups))
	var wg sync.WaitGroup
	for i, g := range groups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if p := recover(); p != nil {
					results[i] = result{err: fmt.Errorf("panic: %v", p)}
				}
			}()
			limit := promoteSearchCap
			if len(g) == 1 {
				limit = promoteMax
			}
			r := &results[i]
			r.prs, r.count, r.read, r.err = c.promoteSearch(ctx, g, PromoteText(q, g), limit)
			if r.err == nil && len(g) > 1 && r.count > r.read {
				r.short, r.err = c.promoteShort(ctx, q, g, r.prs)
			}
		}()
	}
	wg.Wait()
	for i, g := range groups {
		r := results[i]
		if r.err != nil {
			return PromoteFound{}, r.err
		}
		for _, p := range r.prs {
			out.PRs[p.Repo] = append(out.PRs[p.Repo], p)
		}
		out.Short = append(out.Short, r.short...)
		if len(g) == 1 && r.count > r.read {
			out.Notes[g[0]] = append(out.Notes[g[0]], fmt.Sprintf("promote: %s: showing %d of %d PRs for %q", g[0].Name, r.read, r.count, PromoteText(q, g)))
		}
	}
	return out, nil
}

// promoteShort is the repos of a cut-short search that came back with
// fewer PRs than they match: each repo's count, in one request of
// aliased searches that read no PRs.
func (c *GitHub) promoteShort(ctx context.Context, q PromoteQuery, repos []model.Repo, read []*model.PR) ([]model.Repo, error) {
	var decl, aliases strings.Builder
	vars := map[string]any{}
	for i, r := range repos {
		if i > 0 {
			decl.WriteString(", ")
		}
		fmt.Fprintf(&decl, "$q%d: String!", i)
		fmt.Fprintf(&aliases, "\n  c%d: search(query: $q%d, type: ISSUE, first: 1) { issueCount }", i, i)
		vars[fmt.Sprintf("q%d", i)] = PromoteText(q, []model.Repo{r})
	}
	data, _, err := c.graphql(ctx, "query("+decl.String()+") {\n  "+rateLimitField+aliases.String()+"\n}\n", vars)
	if err != nil {
		return nil, err
	}
	got := map[model.Repo]int{}
	for _, p := range read {
		got[p.Repo]++
	}
	var short []model.Repo
	for i, r := range repos {
		var n struct {
			IssueCount int `json:"issueCount"`
		}
		alias := fmt.Sprintf("c%d", i)
		if ok, err := data.get(alias, &n); err != nil || !ok {
			short = append(short, r) // not counted: read it on its own
			continue
		}
		if n.IssueCount > got[r] {
			short = append(short, r)
		}
	}
	return short, nil
}

// promoteSearch reads one search's PRs, page after page up to limit:
// count is what it matched, read what came back. A PR is placed in its
// repository (the one repo of a one-repo search).
func (c *GitHub) promoteSearch(ctx context.Context, repos []model.Repo, query string, limit int) (prs []*model.PR, count, read int, err error) {
	var nodes []json.RawMessage
	after := any(nil)
	for {
		data, errs, err := c.graphql(ctx, promoteSearchQuery(), map[string]any{"q": query, "after": after})
		if err != nil {
			return nil, 0, 0, err
		}
		var s promoteSearch
		ok, err := data.get("s", &s)
		if err != nil || !ok {
			msg := "no answer"
			if err != nil {
				msg = err.Error()
			}
			for _, e := range errs {
				if e.pathIs("s") && e.Message != "" {
					msg = e.Message
				}
			}
			return nil, 0, 0, fmt.Errorf("searching %s: %s", query, msg)
		}
		if after == nil {
			count = s.IssueCount
		}
		nodes = append(nodes, s.Nodes...)
		if !s.PageInfo.HasNextPage || s.PageInfo.EndCursor == "" || len(nodes) >= limit || len(s.Nodes) == 0 {
			break
		}
		after = s.PageInfo.EndCursor
	}
	byName := make(map[string]model.Repo, len(repos))
	for _, r := range repos {
		byName[strings.ToLower(r.String())] = r
	}
	for _, raw := range nodes {
		var pr struct {
			model.PR
			Repository struct {
				NameWithOwner string `json:"nameWithOwner"`
			} `json:"repository"`
		}
		if json.Unmarshal(raw, &pr) != nil || pr.Number == 0 {
			continue
		}
		p := pr.PR
		repo, ok := byName[strings.ToLower(pr.Repository.NameWithOwner)]
		switch {
		case ok:
		case len(repos) == 1:
			repo = repos[0]
		default:
			continue // not one of the asked repos: a renamed one
		}
		p.Repo = repo
		prs = append(prs, &p)
	}
	return prs, count, len(nodes), nil
}

// IsAncestor reports whether commit a is on b's history (a == b counts):
// the compare of a...b says "ahead" or "identical". It reads one commit
// of the compare at most.
func (c *GitHub) IsAncestor(ctx context.Context, repo model.Repo, a, b string) (bool, error) {
	var raw struct {
		Status string `json:"status"`
	}
	path := repoPath(repo, "compare/"+url.PathEscape(a)+"..."+url.PathEscape(b)+"?per_page=1")
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return false, err
	}
	return raw.Status == "ahead" || raw.Status == "identical", nil
}

// PRCommits is a PR's own commits with their parents, oldest first.
// GitHub lists at most 250 (pages of 100, the third one short).
func (c *GitHub) PRCommits(ctx context.Context, repo model.Repo, number int) ([]CompareCommit, error) {
	var out []CompareCommit
	for page := 1; page <= 3; page++ {
		var raw []struct {
			SHA     string `json:"sha"`
			Parents []struct {
				SHA string `json:"sha"`
			} `json:"parents"`
		}
		path := repoPath(repo, fmt.Sprintf("pulls/%d/commits?per_page=100&page=%d", number, page))
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
			return nil, err
		}
		for _, r := range raw {
			cc := CompareCommit{SHA: r.SHA}
			for _, p := range r.Parents {
				cc.Parents = append(cc.Parents, p.SHA)
			}
			out = append(out, cc)
		}
		if len(raw) < 100 {
			break
		}
	}
	return out, nil
}

// CommitChange reads a commit's parents and changed files (up to ten
// pages of 100).
func (c *GitHub) CommitChange(ctx context.Context, repo model.Repo, sha string) (model.CommitChange, error) {
	var out model.CommitChange
	for page := 1; page <= 10; page++ {
		var raw struct {
			SHA     string `json:"sha"`
			Parents []struct {
				SHA string `json:"sha"`
			} `json:"parents"`
			Files []model.ChangedFile `json:"files"`
		}
		path := repoPath(repo, fmt.Sprintf("commits/%s?per_page=100&page=%d", url.PathEscape(sha), page))
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
			return out, err
		}
		if page == 1 {
			out.SHA = raw.SHA
			for _, p := range raw.Parents {
				out.Parents = append(out.Parents, p.SHA)
			}
		}
		out.Files = append(out.Files, raw.Files...)
		if len(raw.Files) < 100 {
			return out, nil
		}
	}
	out.Truncated = true
	return out, nil
}

// BlobAt is the blob sha of path at ref; exists is false when there is no
// such file there (a 404).
func (c *GitHub) BlobAt(ctx context.Context, repo model.Repo, path, ref string) (sha string, exists bool, err error) {
	var raw struct {
		Type string `json:"type"`
		SHA  string `json:"sha"`
	}
	p := repoPath(repo, "contents/"+escapeRef(path)+"?ref="+url.QueryEscape(ref))
	if err := c.restJSON(ctx, http.MethodGet, p, nil, &raw); err != nil {
		if e, ok := AsError(err); ok && e.Status == http.StatusNotFound {
			return "", false, nil
		}
		return "", false, err
	}
	if raw.Type != "" && raw.Type != "file" {
		return "", false, fmt.Errorf("%s at %s is a %s, not a file", path, ref, raw.Type)
	}
	return raw.SHA, true, nil
}

// BlobBase64 is a blob's content, base64-encoded (as GitHub stores it,
// without the line breaks).
func (c *GitHub) BlobBase64(ctx context.Context, repo model.Repo, sha string) (string, error) {
	var raw struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := c.restJSON(ctx, http.MethodGet, repoPath(repo, "git/blobs/"+url.PathEscape(sha)), nil, &raw); err != nil {
		return "", err
	}
	if raw.Encoding != "base64" {
		return "", fmt.Errorf("blob %s came back as %q, not base64", sha, raw.Encoding)
	}
	return strings.NewReplacer("\n", "", "\r", "").Replace(raw.Content), nil
}

// BranchHead is a branch's tip.
func (c *GitHub) BranchHead(ctx context.Context, repo model.Repo, branch string) (string, error) {
	var raw struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.restJSON(ctx, http.MethodGet, repoPath(repo, "git/ref/heads/"+escapeRef(branch)), nil, &raw); err != nil {
		return "", err
	}
	return raw.Object.SHA, nil
}

// ---- promotion writes ----

// CreateBranch creates refs/heads/<branch> at sha (contents write).
func (c *GitHub) CreateBranch(ctx context.Context, repo model.Repo, branch, sha string) error {
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, "git/refs"),
		map[string]any{"ref": "refs/heads/" + branch, "sha": sha}, nil)
}

// DeleteRef deletes a ref named without its "refs/" prefix
// ("heads/promote/12-stage", "tags/hold/612").
func (c *GitHub) DeleteRef(ctx context.Context, repo model.Repo, ref string) error {
	return c.restJSON(ctx, http.MethodDelete, repoPath(repo, "git/refs/"+escapeRef(ref)), nil, nil)
}

// CommitOnBranch commits file changes on top of branch with GraphQL's
// createCommitOnBranch, which GitHub signs: the commit lands only while
// the branch is still at expectedHead. adds carry base64 contents. It
// returns the new commit's oid.
func (c *GitHub) CommitOnBranch(ctx context.Context, repo model.Repo, branch, expectedHead, headline, body string, adds []model.FileAdd, dels []string) (string, error) {
	const m = `mutation($input: CreateCommitOnBranchInput!) {
  createCommitOnBranch(input: $input) { commit { oid } }
}`
	additions := make([]map[string]any, 0, len(adds))
	for _, a := range adds {
		additions = append(additions, map[string]any{"path": a.Path, "contents": a.Base64})
	}
	deletions := make([]map[string]any, 0, len(dels))
	for _, d := range dels {
		deletions = append(deletions, map[string]any{"path": d})
	}
	input := map[string]any{
		"branch":          map[string]any{"repositoryNameWithOwner": repo.String(), "branchName": branch},
		"expectedHeadOid": expectedHead,
		"message":         map[string]any{"headline": headline, "body": body},
		"fileChanges":     map[string]any{"additions": additions, "deletions": deletions},
	}
	data, errs, err := c.graphql(ctx, m, map[string]any{"input": input})
	if err != nil {
		return "", err
	}
	if len(errs) > 0 {
		return "", fmt.Errorf("createCommitOnBranch: %s", errs[0].Message)
	}
	var res struct {
		Commit struct {
			Oid string `json:"oid"`
		} `json:"commit"`
	}
	if ok, err := data.get("createCommitOnBranch", &res); err != nil || !ok || res.Commit.Oid == "" {
		return "", fmt.Errorf("createCommitOnBranch: no commit came back")
	}
	return res.Commit.Oid, nil
}

// CreatePR opens a PR from head into base and returns its number.
func (c *GitHub) CreatePR(ctx context.Context, repo model.Repo, base, head, title, body string) (int, error) {
	var raw struct {
		Number int `json:"number"`
	}
	err := c.restJSON(ctx, http.MethodPost, repoPath(repo, "pulls"),
		map[string]any{"base": base, "head": head, "title": title, "body": body}, &raw)
	return raw.Number, err
}

// CreateTag creates an annotated tag name on the commit sha with message
// (a tag object, then refs/tags/<name>); the tagger is the token's user.
func (c *GitHub) CreateTag(ctx context.Context, repo model.Repo, name, message, sha string) error {
	var obj struct {
		SHA string `json:"sha"`
	}
	if err := c.restJSON(ctx, http.MethodPost, repoPath(repo, "git/tags"),
		map[string]any{"tag": name, "message": message, "object": sha, "type": "commit"}, &obj); err != nil {
		return err
	}
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, "git/refs"),
		map[string]any{"ref": "refs/tags/" + name, "sha": obj.SHA}, nil)
}
