package ui

import (
	"context"
	"strings"
	"sync"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// aheadMax caps the compare calls one refresh makes for stale approvals;
// the rest wait for the next refresh (each pair is fetched once).
const aheadMax = 8

// aheadCache remembers how far a head is ahead of a stale approval's
// commit. Both shas are fixed points, so an answer never goes stale.
type aheadCache struct {
	mu sync.Mutex
	n  map[string]int
}

// read finds every PR whose approval is stale and reads how far its
// head is ahead, one compare call per new (repo, approved, head), side
// by side (its counts alone: CompareCounts); apply then sets ApprovalAhead. read only reads the PRs, so
// it runs beside the workflows; keys[i] is prs[i]'s pair ("" for none).
// Advisory: a failed compare leaves the count out of the reason and is
// retried next time.
func (a *aheadCache) read(ctx context.Context, gh ghapi.Client, prs []*model.PR, me string) (keys []string) {
	type ask struct {
		repo       model.Repo
		base, head string
	}
	keys = make([]string, len(prs))
	asks := map[string]ask{}
	for i, pr := range prs {
		s := model.StuckOf(pr, nil, me)
		if s.Kind != model.StuckStale || s.ApprovedSHA == "" || s.HeadSHA == "" {
			continue
		}
		key := pr.Repo.String() + "\x00" + s.ApprovedSHA + "\x00" + s.HeadSHA
		keys[i] = key
		a.mu.Lock()
		_, ok := a.n[key]
		a.mu.Unlock()
		if !ok && len(asks) < aheadMax {
			asks[key] = ask{pr.Repo, s.ApprovedSHA, s.HeadSHA}
		}
	}
	var wg sync.WaitGroup
	for key, q := range asks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }() // a panic is an unanswered compare: the chip waits
			c, err := gh.CompareCounts(ctx, q.repo, q.base, q.head)
			if err != nil {
				return
			}
			a.mu.Lock()
			if a.n == nil {
				a.n = map[string]int{}
			}
			a.n[key] = c.AheadBy
			a.mu.Unlock()
		}()
	}
	wg.Wait()
	// the cache keeps the pairs in view, no more
	inView := make(map[string]bool, len(keys))
	for _, k := range keys {
		inView[k] = true
	}
	a.mu.Lock()
	for k := range a.n {
		if !inView[k] {
			delete(a.n, k)
		}
	}
	a.mu.Unlock()
	return keys
}

// apply sets each PR's ApprovalAhead from what read found.
func (a *aheadCache) apply(prs []*model.PR, keys []string) {
	for i, pr := range prs {
		if keys[i] == "" {
			continue
		}
		a.mu.Lock()
		n, ok := a.n[keys[i]]
		a.mu.Unlock()
		if ok {
			pr.ApprovalAhead = n
		}
	}
}

// blockedMax bounds the branches whose rules one refresh reads.
const blockedMax = 12

// blockedBranch is a base branch whose rules a blocked PR waits on.
type blockedBranch struct {
	repo model.Repo
	base string
}

// readBlocked reads the base branch's rules of every PR GitHub blocks,
// once per branch (side by side; a repeat is a conditional request);
// applyBlocked then sets BlockedWhy against the PR's own checks and
// reviews. It only reads the PRs. Advisory: rules that can't be read
// leave the generic reason.
func readBlocked(ctx context.Context, gh ghapi.Client, prs []*model.PR) map[blockedBranch]model.BranchRules {
	type branch = blockedBranch
	want := map[branch]bool{}
	for _, pr := range prs {
		if strings.EqualFold(pr.MergeStateStatus, "BLOCKED") && pr.BaseRefName != "" && len(want) < blockedMax {
			want[branch{pr.Repo, pr.BaseRefName}] = true
		}
	}
	if len(want) == 0 {
		return nil
	}
	var mu sync.Mutex
	rules := map[branch]model.BranchRules{}
	var wg sync.WaitGroup
	for b := range want {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }() // a panic is rules not read
			r, err := gh.BranchRules(ctx, b.repo, b.base)
			if err != nil {
				return
			}
			mu.Lock()
			rules[b] = r
			mu.Unlock()
		}()
	}
	wg.Wait()
	return rules
}

// applyBlocked sets each blocked PR's BlockedWhy from the rules read.
func applyBlocked(prs []*model.PR, rules map[blockedBranch]model.BranchRules) {
	for _, pr := range prs {
		if strings.EqualFold(pr.MergeStateStatus, "BLOCKED") {
			r := rules[blockedBranch{pr.Repo, pr.BaseRefName}]
			pr.BlockedWhy, pr.BlockedRunningSince = model.BlockedState(pr, r)
		}
	}
}
