package ui

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/codeowners"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// A PR needs no review when its base branch's rules ask for a code
// owner's review and no approvals, and no line of the base branch's
// CODEOWNERS names an owner for any path it changes: GitHub then merges
// it with no review at all. GitHub's reviewDecision can't say so (it is
// empty on such a branch whether a code owner is owed or not), so it is
// worked out here, and every doubt counts as a review owed.

// noReviewHeader names the list section of PRs that need no review.
const noReviewHeader = "no review needed"

// noReviewPatience is how long a PR that needs no review may wait
// without auto-merge before its chip says so in red: the author forgot
// to arm it, or is waiting for an approval nobody owes.
const noReviewPatience = 10 * time.Minute

// noReviewBranchMax bounds the base branches whose rules and CODEOWNERS
// one refresh reads; noReviewPRMax the PRs whose changed paths it reads
// (a head read once on a base is not read again).
const (
	noReviewBranchMax = 12
	noReviewPRMax     = 30
)

// noReviewCache remembers what a refresh worked out. A PR's paths are
// fixed for its head and base, so they are read once; the rules and
// CODEOWNERS are read every refresh (conditionally: an unchanged answer
// costs no rate limit), and the verdicts redone from them.
type noReviewCache struct {
	mu      sync.Mutex
	paths   map[string]ghapi.ChangedPaths // "owner/name#N" -> its last read
	verdict map[string]bool               // noReviewKey -> no review owed
	// blocked: the verdicts whose PR GitHub blocked, for checks still
	// running only, when the veto let them stand
	blocked map[string]bool
}

func noReviewPRKey(pr *model.PR) string {
	return fmt.Sprintf("%s#%d", pr.Repo, pr.Number)
}

// noReviewKey names a verdict: the PR, its base and its head. A push or
// a retarget is a new question.
func noReviewKey(pr *model.PR) string {
	return noReviewPRKey(pr) + "@" + pr.BaseRefName + "@" + pr.HeadRefOid
}

// noReviewCandidate: an open, ready PR GitHub gives no verdict on,
// nobody asked to change and nobody has a review request pending on
// (whoever asked wants that review, whatever CODEOWNERS says). Only
// these are worked out.
func noReviewCandidate(pr *model.PR) bool {
	return pr != nil && (pr.State == "" || pr.State == "OPEN") && !pr.IsDraft &&
		pr.ReviewDecision == "" && pr.BaseRefName != "" && pr.HeadRefOid != "" &&
		pr.ReadInPart == "" && changesRequestedBy(pr) == "" &&
		pr.ReviewRequests != nil && pr.ReviewRequests.TotalCount == 0 // unread is a doubt
}

type noReviewBranch struct {
	repo model.Repo
	base string
}

// read works out, for every candidate in prs in one of repos (the
// repos whose every PR is listed: a PR found by a review request was
// asked of someone, so it is no candidate), whether it needs a review,
// and returns the verdicts unpublished: veto takes back what GitHub's
// merge state contradicts and only then publishes them for is. The
// screen reads the cache while a refresh runs, so a verdict published
// here would undo the last veto until this refresh's ran. It only reads
// the PRs, so it runs beside the workflows. Advisory: anything it can't
// read leaves the PR as needing a review.
func (c *noReviewCache) read(ctx context.Context, gh ghapi.Client, prs []*model.PR, repos []model.Repo) map[string]bool {
	watched := map[model.Repo]bool{}
	for _, r := range repos {
		watched[r] = true
	}
	var cands []*model.PR
	branches := map[noReviewBranch]bool{}
	for _, pr := range prs {
		if !noReviewCandidate(pr) || !watched[pr.Repo] {
			continue
		}
		b := noReviewBranch{pr.Repo, pr.BaseRefName}
		if !branches[b] && len(branches) >= noReviewBranchMax {
			continue
		}
		branches[b] = true
		cands = append(cands, pr)
	}
	verdict := map[string]bool{}
	inView := map[string]bool{}
	for _, pr := range cands {
		inView[noReviewPRKey(pr)] = true
	}
	defer func() {
		c.mu.Lock()
		// the paths kept are the PRs in view, no more
		for k := range c.paths {
			if !inView[k] {
				delete(c.paths, k)
			}
		}
		c.mu.Unlock()
	}()
	if len(cands) == 0 {
		return verdict
	}
	// the rules, then the CODEOWNERS of the branches whose rules ask
	// for a code owner, no approvals and no reviewers by file pattern
	usable := map[noReviewBranch]*codeowners.File{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for b := range branches {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }() // a panic is a branch not read
			rules, err := gh.BranchRules(ctx, b.repo, b.base)
			if err != nil || !rules.Known || !rules.CodeOwner || rules.Approvals > 0 || rules.ReviewersByPath {
				return
			}
			if f := readOwners(ctx, gh, b); f != nil {
				mu.Lock()
				usable[b] = f
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(usable) == 0 {
		return verdict
	}
	// the changed paths of the candidates on those branches not yet read
	// for their head and base
	byRepo := map[model.Repo][]int{}
	want := 0
	c.mu.Lock()
	for _, pr := range cands {
		if _, ok := usable[noReviewBranch{pr.Repo, pr.BaseRefName}]; !ok {
			continue
		}
		if p, ok := c.paths[noReviewPRKey(pr)]; ok && p.Head == pr.HeadRefOid && p.Base == pr.BaseRefName {
			continue
		}
		if want < noReviewPRMax {
			byRepo[pr.Repo] = append(byRepo[pr.Repo], pr.Number)
			want++
		}
	}
	c.mu.Unlock()
	for repo, nums := range byRepo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }() // a panic is paths not read
			got, _ := gh.ChangedPaths(ctx, repo, nums)
			c.mu.Lock()
			if c.paths == nil {
				c.paths = map[string]ghapi.ChangedPaths{}
			}
			for n, p := range got {
				c.paths[fmt.Sprintf("%s#%d", repo, n)] = p
			}
			c.mu.Unlock()
		}()
	}
	wg.Wait()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, pr := range cands {
		owners, ok := usable[noReviewBranch{pr.Repo, pr.BaseRefName}]
		p, read := c.paths[noReviewPRKey(pr)]
		if !ok || !read || p.Head != pr.HeadRefOid || p.Base != pr.BaseRefName ||
			!p.Whole() || len(p.Paths) == 0 || p.Total > ghapi.PathsMax {
			continue
		}
		owned := false
		for _, path := range p.Paths {
			if owners.Owned(path) {
				owned = true
				break
			}
		}
		if !owned {
			verdict[noReviewKey(pr)] = true
		}
	}
	return verdict
}

// readOwners reads and parses the CODEOWNERS in force on branch b: the
// first of codeowners.Paths that exists there, in GitHub's order every
// time (a file added at a higher place takes over). nil when none
// exists, one can't be read, or it uses syntax this reader can't apply.
func readOwners(ctx context.Context, gh ghapi.Client, b noReviewBranch) *codeowners.File {
	for _, p := range codeowners.Paths {
		data, _, err := gh.FileContents(ctx, b.repo, p, b.base)
		if err != nil {
			if e, ok := ghapi.AsError(err); ok && e.Status == http.StatusNotFound {
				continue
			}
			return nil // can't tell
		}
		f, err := codeowners.Parse(data)
		if err != nil {
			return nil
		}
		return f
	}
	// no file at all: a token that can't read the repo's contents sees
	// the same 404s, so absence proves nothing
	return nil
}

// veto takes back from verdict (read's) the PRs GitHub blocks for
// anything but required checks still running: a code owner's review it
// asks for, or a block nothing here can name (the rules say a check
// failed, or name nothing). That over-vetoes (a red check, an unsigned
// commit), and an over-veto only puts the PR back among the reviews.
// Then it publishes what is left for is. It runs once the refresh's
// blocked reasons are set, so every copy of the PR (the list's, the
// detail's) gets the same answer from is.
func (c *noReviewCache) veto(prs []*model.PR, verdict map[string]bool) {
	if c == nil {
		return
	}
	blocked := map[string]bool{}
	for _, pr := range prs {
		if !strings.EqualFold(pr.MergeStateStatus, "BLOCKED") {
			continue
		}
		if !pr.BlockedRunningSince.IsZero() {
			blocked[noReviewKey(pr)] = true
			continue
		}
		delete(verdict, noReviewKey(pr))
	}
	c.mu.Lock()
	c.verdict, c.blocked = verdict, blocked
	c.mu.Unlock()
}

// is reports whether pr needs no review: the last refresh worked it out
// for this head and base, and GitHub's merge state did not contradict it.
func (c *noReviewCache) is(pr *model.PR) bool {
	if c == nil || !noReviewCandidate(pr) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := noReviewKey(pr)
	// a copy read since (a detail, a set approve's read) that GitHub now
	// blocks, when the refresh's copy was not blocked: the veto never saw
	// that block, so it counts as a review owed
	if strings.EqualFold(pr.MergeStateStatus, "BLOCKED") && !c.blocked[key] {
		return false
	}
	return c.verdict[key]
}

// noAutoMergeSince is when a PR's wait for auto-merge began: when it
// was opened or its head was last committed, whichever is later.
func noAutoMergeSince(pr *model.PR) time.Time {
	since := pr.CreatedAt
	if c := pr.Commits.Last(); c != nil && c.CommittedDate.After(since) {
		since = c.CommittedDate
	}
	return since
}

// noReviewNote is the second chip of a PR that needs no review: whether
// GitHub will merge it by itself. Unarmed past noReviewPatience, it is
// red and says how long.
func noReviewNote(pr *model.PR) (label, style string) {
	if pr.AutoMerge != nil {
		return "auto-merge armed", "chip.approved"
	}
	since := noAutoMergeSince(pr)
	if now := clock.Now(); !since.IsZero() && now.Sub(since) >= noReviewPatience {
		age, _ := clock.ShortAge(since, now)
		return "auto-merge NOT armed · " + age, "chip.fail"
	}
	return "auto-merge NOT armed", "chip.state"
}
