package ghapi

import (
	"context"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// listChunk is how many repos share one aliased list request.
const listChunk = 4

// listWorkers caps the list requests in flight: GitHub's secondary
// limits frown on many concurrent requests from one token.
const listWorkers = 6

// listRowsChunk is how many PRs share one request of the split read.
const listRowsChunk = 10

// listLightBelow: a repo with fewer open PRs than this is read whole
// again; one request holds that many rows with room to spare.
const listLightBelow = 10

// listRepoNode is one alias of the list query.
type listRepoNode struct {
	ViewerPermission string `json:"viewerPermission"`
	Issues           struct {
		TotalCount int            `json:"totalCount"`
		Nodes      []*model.Issue `json:"nodes"`
	} `json:"issues"`
	PullRequests struct {
		TotalCount int         `json:"totalCount"`
		Nodes      []*model.PR `json:"nodes"`
	} `json:"pullRequests"`
}

// ListOpen reads every repo's open PRs and issues: one aliased GraphQL
// request per chunk of four repos, at most listWorkers in flight. A null
// alias becomes that repo's Err; an error on an alias's issues path
// becomes a note (fine-grained PATs without Issues: read); a repo with
// more open than one page shows gets a note too. A chunk that fails
// outright (network, 5xx, no data at all) sets Err on each of its repos
// and the other chunks still land; the call itself fails only on a
// rate limit, which must back the whole refresh off, or when every
// chunk failed, which is an outage rather than a blip.
//
// A repo too heavy for one request is read in parts (listSplit): GitHub
// ends a request after about ten seconds, and dozens of open PRs with
// dozens of checks each take longer. A chunk that times out or gets a
// 5xx is read again that way, repo by repo, in the same call; a repo
// that needed it, and one whose chunk answered slowly, go straight to
// the split read from then on, until its open PRs are few again.
func (c *GitHub) ListOpen(ctx context.Context, repos []model.Repo) (map[model.Repo]ListResult, error) {
	out := make(map[model.Repo]ListResult, len(repos))
	if len(repos) == 0 {
		return out, nil
	}
	var whole, heavy []model.Repo
	for _, r := range repos {
		if c.isHeavy(r) {
			heavy = append(heavy, r)
		} else {
			whole = append(whole, r)
		}
	}
	var mu sync.Mutex
	var g errgroup.Group // no shared cancel: one chunk's 502 must not abort the rest
	g.SetLimit(listWorkers)
	var firstErr error
	chunks, failed := 0, 0
	// land records one chunk's outcome: its repos' results, and the
	// request failure, if any, that left every one of them unread
	land := func(res map[model.Repo]ListResult, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			failed++
			if firstErr == nil || (IsRateLimit(err) && !IsRateLimit(firstErr)) {
				firstErr = err
			}
		}
		for r, lr := range res {
			out[r] = lr
		}
	}
	for start := 0; start < len(whole); start += listChunk {
		end := min(start+listChunk, len(whole))
		chunk := whole[start:end]
		chunks++
		g.Go(func() error {
			sctx, took := timeServed(ctx)
			res, err := c.listChunk(sctx, chunk)
			switch {
			case err == nil:
				if c.slowAfter > 0 && time.Duration(took.Load()) > c.slowAfter {
					for r, lr := range res {
						if lr.Err == nil && len(lr.PRs) >= listLightBelow {
							c.setHeavy(r, true)
						}
					}
				}
			case tooHeavy(err) && ctx.Err() == nil:
				res, err = c.listSplitEach(ctx, chunk)
			default:
				res = make(map[model.Repo]ListResult, len(chunk))
				for _, r := range chunk {
					res[r] = ListResult{Err: err}
				}
			}
			land(res, err)
			return nil
		})
	}
	for _, r := range heavy {
		chunks++
		g.Go(func() error {
			lr, err := c.listSplit(ctx, r)
			land(map[model.Repo]ListResult{r: lr}, err)
			return nil
		})
	}
	_ = g.Wait()
	if firstErr != nil && (IsRateLimit(firstErr) || failed == chunks) {
		return out, firstErr
	}
	return out, nil
}

// listChunk runs one aliased request for up to listChunk repos.
func (c *GitHub) listChunk(ctx context.Context, repos []model.Repo) (map[model.Repo]ListResult, error) {
	vars := make(map[string]any, 2*len(repos))
	for i, r := range repos {
		vars[fmt.Sprintf("o%d", i)] = r.Owner
		vars[fmt.Sprintf("n%d", i)] = r.Name
	}
	data, errs, err := c.graphql(ctx, listQuery(len(repos)), vars)
	if err != nil {
		return nil, err
	}
	out := make(map[model.Repo]ListResult, len(repos))
	for i, r := range repos {
		alias := fmt.Sprintf("r%d", i)
		var node listRepoNode
		if err := repoNode(data, errs, alias, &node); err != nil {
			out[r] = ListResult{Err: err}
			continue
		}
		lr := listResult(r, alias, &node, errs)
		for _, p := range node.PullRequests.Nodes {
			if p != nil {
				p.Repo = r
				lr.PRs = append(lr.PRs, p)
			}
		}
		lr.Notes = append(lr.Notes, listCapNotes(len(lr.PRs), &node, len(lr.Issues))...)
		out[r] = lr
	}
	return out, nil
}

// listResult is what both reads take from a repo's node besides its PRs:
// the permission, the issues, and a note when the token may not read
// issues or GitHub would not answer for the PRs.
func listResult(r model.Repo, alias string, node *listRepoNode, errs []gqlError) ListResult {
	lr := ListResult{Permission: node.ViewerPermission}
	for _, e := range errs {
		if e.pathIs(alias, "issues") {
			msg := e.Message
			if msg == "" {
				msg = "GraphQL error"
			}
			lr.Notes = append(lr.Notes, "issues hidden — token needs Issues: read ("+msg+")")
			break
		}
	}
	// an error on the PR list itself, not on something inside a PR (a
	// fine-grained token's hidden check contexts are errors too, deeper
	// down): no PRs here means "not read", never "none open"
	if node.PullRequests.Nodes == nil {
		for _, e := range errs {
			if len(e.Path) == 2 && e.pathIs(alias, "pullRequests") {
				msg := e.Message
				if msg == "" {
					msg = "GraphQL error"
				}
				lr.Notes = append(lr.Notes, "open PRs not read ("+msg+")")
				break
			}
		}
	}
	for _, is := range node.Issues.Nodes {
		if is != nil {
			is.Repo = r
			lr.Issues = append(lr.Issues, is)
		}
	}
	return lr
}

// listCapNotes says when a repo has more open than one page shows.
func listCapNotes(prs int, node *listRepoNode, issues int) []string {
	var notes []string
	if t := node.PullRequests.TotalCount; t > prs {
		notes = append(notes, fmt.Sprintf("showing the newest %d of %d open PRs", prs, t))
	}
	if t := node.Issues.TotalCount; t > issues {
		notes = append(notes, fmt.Sprintf("showing the newest %d of %d open issues", issues, t))
	}
	return notes
}

// listSplitEach reads a chunk's repos by the split read, after their
// shared request failed. Its error is a rate limit, or the failure that
// left every repo unread.
func (c *GitHub) listSplitEach(ctx context.Context, repos []model.Repo) (map[model.Repo]ListResult, error) {
	res := make(map[model.Repo]ListResult, len(repos))
	errs := make([]error, len(repos))
	lrs := make([]ListResult, len(repos))
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lrs[i], errs[i] = c.listSplit(ctx, r)
		}()
	}
	wg.Wait()
	var first error
	unread := 0
	for i, r := range repos {
		res[r] = lrs[i]
		if err := errs[i]; err != nil {
			unread++
			if first == nil || (IsRateLimit(err) && !IsRateLimit(first)) {
				first = err
			}
		}
	}
	if first != nil && (IsRateLimit(first) || unread == len(repos)) {
		return res, first
	}
	return res, nil
}

// listSplit reads one repo in parts: its issues and its open PRs'
// numbers in one request, then the PRs as rows, listRowsChunk to a
// request, a few in flight. Its error is a request failure that left the
// repo unread (the result's Err says the same); a repo the token cannot
// see has an Err and no error. A read that worked settles whether the
// repo goes this way next time.
func (c *GitHub) listSplit(ctx context.Context, r model.Repo) (ListResult, error) {
	data, errs, err := c.graphql(ctx, lightListQuery(), map[string]any{"o0": r.Owner, "n0": r.Name})
	if err != nil {
		return ListResult{Err: err}, err
	}
	var node listRepoNode
	if err := repoNode(data, errs, "l0", &node); err != nil {
		return ListResult{Err: err}, nil
	}
	lr := listResult(r, "l0", &node, errs)
	var nums []int
	for _, p := range node.PullRequests.Nodes {
		if p != nil {
			nums = append(nums, p.Number)
		}
	}
	nchunks := (len(nums) + listRowsChunk - 1) / listRowsChunk
	rows := make([]listRows, nchunks)
	var g errgroup.Group
	g.SetLimit(listWorkers)
	for i := range nchunks {
		g.Go(func() error {
			rows[i] = c.listRows(ctx, r, nums[i*listRowsChunk:min((i+1)*listRowsChunk, len(nums))], true)
			return nil
		})
	}
	_ = g.Wait()
	unread := 0
	var cause error
	for _, part := range rows {
		if part.err != nil && (cause == nil || (IsRateLimit(part.err) && !IsRateLimit(cause))) {
			cause = part.err
		}
		unread += part.unread
		lr.PRs = append(lr.PRs, part.prs...)
	}
	if cause != nil && (IsRateLimit(cause) || unread == len(nums)) {
		return ListResult{Err: cause}, cause
	}
	if unread > 0 {
		lr.Notes = append(lr.Notes, fmt.Sprintf("couldn't read %d of %d open PRs — r retries", unread, len(nums)))
	}
	lr.Notes = append(lr.Notes, listCapNotes(len(nums), &node, len(lr.Issues))...)
	c.setHeavy(r, node.PullRequests.TotalCount >= listLightBelow)
	return lr, nil
}

// listRows is one rows request's outcome: the PRs still open, how many
// of the asked numbers could not be read, and why.
type listRows struct {
	prs    []*model.PR
	unread int
	err    error
}

// listRows reads the PRs numbered nums as list rows. A request that
// times out or gets a 5xx is tried once more as two halves (halve): half
// the rows is half the work for GitHub. A rate limit is never retried.
func (c *GitHub) listRows(ctx context.Context, r model.Repo, nums []int, halve bool) listRows {
	vars := repoVars(r)
	for i, n := range nums {
		vars[fmt.Sprintf("x%d", i)] = n
	}
	data, _, err := c.graphql(ctx, listRowsQuery(len(nums)), vars)
	if err != nil {
		if halve && len(nums) > 1 && tooHeavy(err) && ctx.Err() == nil {
			mid := len(nums) / 2
			a := c.listRows(ctx, r, nums[:mid], false)
			if IsRateLimit(a.err) {
				return listRows{unread: len(nums), err: a.err}
			}
			b := c.listRows(ctx, r, nums[mid:], false)
			if IsRateLimit(b.err) {
				return listRows{unread: len(nums), err: b.err}
			}
			out := listRows{prs: append(a.prs, b.prs...), unread: a.unread + b.unread, err: a.err}
			if out.err == nil {
				out.err = b.err
			}
			return out
		}
		return listRows{unread: len(nums), err: err}
	}
	var byAlias map[string]*model.PR
	if ok, err := data.get("p0", &byAlias); err != nil || !ok {
		if err == nil {
			err = &Error{Message: "repository not visible to this token"}
		} else {
			err = &Error{Message: "bad response: " + err.Error()}
		}
		return listRows{unread: len(nums), err: err}
	}
	var out listRows
	for i := range nums {
		p := byAlias[fmt.Sprintf("q%d", i)]
		switch {
		case p == nil:
			out.unread++
		case p.State == "" || p.State == "OPEN":
			p.Repo = r
			out.prs = append(out.prs, p)
		}
	}
	if out.unread > 0 {
		out.err = &Error{Message: fmt.Sprintf("couldn't read %d of %d PRs", out.unread, len(nums))}
	}
	return out
}

// isHeavy reports whether a repo is read by the split read.
func (c *GitHub) isHeavy(r model.Repo) bool {
	c.heavyMu.Lock()
	defer c.heavyMu.Unlock()
	at, ok := c.heavy[r]
	if ok && clock.Now().Sub(at) >= heavyFor {
		delete(c.heavy, r) // try it whole again: a read that is still slow marks it anew
		return false
	}
	return ok
}

func (c *GitHub) setHeavy(r model.Repo, heavy bool) {
	c.heavyMu.Lock()
	defer c.heavyMu.Unlock()
	if !heavy {
		delete(c.heavy, r)
		return
	}
	if c.heavy == nil {
		c.heavy = make(map[model.Repo]time.Time)
	}
	if _, ok := c.heavy[r]; !ok {
		c.heavy[r] = clock.Now() // a split read that keeps it heavy does not restart the clock
	}
}
