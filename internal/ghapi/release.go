package ghapi

import (
	"context"
	"fmt"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// releaseWorkers bounds the release queries in flight.
const releaseWorkers = 6

type releaseNode struct {
	NameWithOwner string `json:"nameWithOwner"`
	IsArchived    bool   `json:"isArchived"`
	Prod          *struct {
		Target struct {
			Oid string `json:"oid"`
		} `json:"target"`
	} `json:"prod"`
	Stage *struct {
		Target struct {
			Oid string `json:"oid"`
		} `json:"target"`
	} `json:"stage"`
	Open struct {
		TotalCount int         `json:"totalCount"`
		Nodes      []*model.PR `json:"nodes"`
	} `json:"open"`
	Merged struct {
		Nodes []*model.PR `json:"nodes"`
	} `json:"merged"`
	OpenNums   numList `json:"openNums"`
	MergedNums numList `json:"mergedNums"`
}

type numList struct {
	Nodes []*struct {
		Number int `json:"number"`
	} `json:"nodes"`
}

// at is the number at index i, or 0.
func (l numList) at(i int) int {
	if i < len(l.Nodes) && l.Nodes[i] != nil {
		return l.Nodes[i].Number
	}
	return 0
}

// ReleasePRs reads every repo's open and recently merged PRs into
// prodBranch plus the tips of prodBranch and stageBranch, one query per
// repo with at most six in flight. A repo that fails for anything but a
// rate limit (a network error gets one retry) comes back with Err; a
// rate limit fails the whole call so the refresh backs off.
func (c *GitHub) ReleasePRs(ctx context.Context, repos []model.Repo, prodBranch, stageBranch string) (map[model.Repo]ReleaseRepo, error) {
	out := make(map[model.Repo]ReleaseRepo, len(repos))
	if len(repos) == 0 {
		return out, nil
	}
	if prodBranch == "" {
		prodBranch = "main"
	}
	if stageBranch == "" {
		stageBranch = prodBranch
	}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(releaseWorkers)
	for _, repo := range repos {
		g.Go(func() error {
			rr, err := c.releaseRepo(gctx, repo, prodBranch, stageBranch)
			if err != nil {
				return err
			}
			mu.Lock()
			out[repo] = rr
			mu.Unlock()
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// releaseRepo reads one repo. Its error return is only ever a rate
// limit; anything else lands in ReleaseRepo.Err.
func (c *GitHub) releaseRepo(ctx context.Context, repo model.Repo, prod, stage string) (ReleaseRepo, error) {
	vars := repoVars(repo)
	vars["prod"] = prod
	vars["prodRef"] = refName(prod)
	vars["stageRef"] = refName(stage)
	var data gqlData
	var errs []gqlError
	var err error
	for attempt := 1; attempt <= 2; attempt++ {
		data, errs, err = c.graphql(ctx, releaseQuery, vars)
		if err == nil {
			break
		}
		if IsRateLimit(err) {
			return ReleaseRepo{}, err
		}
		if attempt == 2 || !isNetwork(err) || ctx.Err() != nil {
			return ReleaseRepo{Err: err}, nil
		}
	}
	var node releaseNode
	if err := repoNode(data, errs, "r0", &node); err != nil {
		return ReleaseRepo{Err: err}, nil
	}
	rr := ReleaseRepo{Name: node.NameWithOwner, Archived: node.IsArchived}
	if n := node.Open.TotalCount - len(node.Open.Nodes); n > 0 {
		rr.Unlisted = n
	}
	if node.Prod != nil {
		rr.ProdOid = node.Prod.Target.Oid
	}
	if node.Stage != nil {
		rr.StageOid = node.Stage.Target.Oid
	}
	listed := map[int]bool{}
	for _, list := range [][]*model.PR{node.Open.Nodes, node.Merged.Nodes} {
		for _, p := range list {
			if p != nil {
				p.Repo = repo
				rr.PRs = append(rr.PRs, p)
				listed[p.Number] = true
			}
		}
	}
	// a null node: GitHub could not answer for one of its fields (the
	// error names the path). The number list names the PR, and its plain
	// fields are read again, so the row stands, marked, instead of
	// vanishing without a word.
	var redo []int
	why := map[int]string{}
	for _, l := range []struct {
		key   string
		nodes []*model.PR
		nums  numList
	}{{"open", node.Open.Nodes, node.OpenNums}, {"merged", node.Merged.Nodes, node.MergedNums}} {
		for i, p := range l.nodes {
			if p != nil {
				continue
			}
			msg := nodeError(errs, l.key, i)
			n := l.nums.at(i)
			if n == 0 {
				rr.Unreadable = append(rr.Unreadable, Unread{Why: msg})
				continue
			}
			if listed[n] || why[n] != "" {
				// the two lists' order moved between them: the number
				// names a PR listed already, so this one is unnamed
				rr.Unreadable = append(rr.Unreadable, Unread{Why: msg})
				continue
			}
			why[n] = msg
			redo = append(redo, n)
		}
	}
	if len(redo) > 0 {
		got, err := c.relBasic(ctx, repo, redo)
		if err != nil && IsRateLimit(err) {
			return ReleaseRepo{}, err
		}
		for i, n := range redo {
			if i < len(got) && got[i] != nil {
				p := got[i]
				p.Repo, p.ReadInPart = repo, why[n]
				rr.PRs = append(rr.PRs, p)
				continue
			}
			msg := why[n]
			if err != nil {
				msg += "; read again: " + err.Error()
			}
			rr.Unreadable = append(rr.Unreadable, Unread{Number: n, Why: msg})
		}
	}
	return rr, nil
}

// relBasic reads the numbered PRs of repo by their plain fields; a PR
// GitHub still will not answer for comes back nil in its place.
func (c *GitHub) relBasic(ctx context.Context, repo model.Repo, nums []int) ([]*model.PR, error) {
	vars := repoVars(repo)
	for i, n := range nums {
		vars[fmt.Sprintf("n%d", i)] = n
	}
	data, errs, err := c.graphql(ctx, relBasicQuery(len(nums)), vars)
	if err != nil {
		return nil, err
	}
	node := map[string]*model.PR{}
	if err := repoNode(data, errs, "r0", &node); err != nil {
		return nil, err
	}
	out := make([]*model.PR, len(nums))
	for i := range nums {
		out[i] = node[fmt.Sprintf("p%d", i)]
	}
	return out, nil
}

// nodeError is GitHub's message for the null node at index i of r0's
// list (the first error whose path runs through r0.<list>.nodes.<i>), or
// a plain stand-in.
func nodeError(errs []gqlError, list string, i int) string {
	for _, e := range errs {
		if e.Message == "" || len(e.Path) < 4 || !e.pathIs("r0", list, "nodes") {
			continue
		}
		if n, ok := e.Path[3].(float64); ok && int(n) == i {
			return e.Message
		}
	}
	return "GitHub returned it without its details"
}
