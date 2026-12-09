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

// noReviewBranchTTL is how long a branch's rules and CODEOWNERS, once
// read, stand before they are read again: they change by a reviewed
// merge, rarely, and a refresh every few seconds need not ask.
const noReviewBranchTTL = 15 * time.Minute

// noReviewBranchMax bounds the base branches whose rules and CODEOWNERS
// one refresh reads; noReviewPRMax the PRs whose changed paths it reads
// (a head read once is not read again).
const (
	noReviewBranchMax = 12
	noReviewPRMax     = 30
)

// noReviewCache remembers what a refresh worked out. paths are fixed for
// a head, so a head is read once; the verdicts are redone every refresh
// from rules and CODEOWNERS read again (conditionally).
type noReviewCache struct {
	mu       sync.Mutex
	paths    map[string]ghapi.ChangedPaths // "owner/name#N" -> its last read
	ownersAt map[string]string             // "owner/name@base" -> where its CODEOWNERS was found
	branches map[string]noReviewBranchRead // "owner/name@base" -> its last reading
	verdict  map[string]bool               // "owner/name#N@head" -> no review owed
}

func noReviewPRKey(pr *model.PR) string {
	return fmt.Sprintf("%s#%d", pr.Repo, pr.Number)
}

// noReviewCandidate: an open, ready PR GitHub gives no verdict on and
// nobody asked to change. Only these are worked out.
func noReviewCandidate(pr *model.PR) bool {
	return pr != nil && (pr.State == "" || pr.State == "OPEN") && !pr.IsDraft &&
		pr.ReviewDecision == "" && pr.BaseRefName != "" && pr.HeadRefOid != "" &&
		pr.ReadInPart == "" && changesRequestedBy(pr) == ""
}

// noReviewBranchRead is one branch's reading: owners is the CODEOWNERS
// in force when the rules ask for a code owner and no approvals and the
// file could be read and applied; nil otherwise (every PR into it needs
// whatever GitHub says).
type noReviewBranchRead struct {
	at     time.Time
	owners *codeowners.File
}

type noReviewBranch struct {
	repo model.Repo
	base string
}

func (b noReviewBranch) key() string { return b.repo.String() + "@" + b.base }

// read works out, for every candidate in prs in one of repos (the
// repos whose every PR is listed: a PR found by a review request was
// asked of someone, so it is no candidate), whether it needs a review;
// is then answers from what it found. It only reads the PRs, so it runs
// beside the workflows. Advisory: anything it can't read leaves the PR
// as needing a review.
func (c *noReviewCache) read(ctx context.Context, gh ghapi.Client, prs []*model.PR, repos []model.Repo) {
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
	defer func() {
		c.mu.Lock()
		c.verdict = verdict
		c.mu.Unlock()
	}()
	if len(cands) == 0 {
		return
	}
	// the rules, then the CODEOWNERS of the branches whose rules ask
	// for a code owner and no approvals; a reading stands for
	// noReviewBranchTTL
	now := clock.Now()
	usable := map[noReviewBranch]*codeowners.File{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for b := range branches {
		c.mu.Lock()
		r, ok := c.branches[b.key()]
		c.mu.Unlock()
		if ok && now.Sub(r.at) < noReviewBranchTTL {
			if r.owners != nil {
				usable[b] = r.owners
			}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }() // a panic is a branch not read
			rules, err := gh.BranchRules(ctx, b.repo, b.base)
			if err != nil {
				return // not read: asked again next refresh
			}
			read := noReviewBranchRead{at: now}
			if rules.Known && rules.CodeOwner && rules.Approvals == 0 {
				read.owners = c.readOwners(ctx, gh, b)
			}
			c.mu.Lock()
			if c.branches == nil {
				c.branches = map[string]noReviewBranchRead{}
			}
			c.branches[b.key()] = read
			c.mu.Unlock()
			if read.owners != nil {
				mu.Lock()
				usable[b] = read.owners
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(usable) == 0 {
		return
	}
	// the changed paths of the candidates on those branches whose head
	// has not been read yet
	byRepo := map[model.Repo][]int{}
	want := 0
	c.mu.Lock()
	for _, pr := range cands {
		if _, ok := usable[noReviewBranch{pr.Repo, pr.BaseRefName}]; !ok {
			continue
		}
		if p, ok := c.paths[noReviewPRKey(pr)]; ok && p.Head == pr.HeadRefOid {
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
	inView := map[string]bool{}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, pr := range cands {
		key := noReviewPRKey(pr)
		inView[key] = true
		owners, ok := usable[noReviewBranch{pr.Repo, pr.BaseRefName}]
		p, read := c.paths[key]
		if !ok || !read || p.Head != pr.HeadRefOid || !p.Whole() || len(p.Paths) == 0 || p.Total > ghapi.PathsMax {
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
			verdict[key+"@"+pr.HeadRefOid] = true
		}
	}
	// the cache keeps the PRs in view, no more
	for k := range c.paths {
		if !inView[k] {
			delete(c.paths, k)
		}
	}
}

// readOwners reads and parses the CODEOWNERS in force on branch b: the
// first of codeowners.Paths that exists there. nil when none exists,
// one can't be read, or it uses syntax this reader can't apply.
func (c *noReviewCache) readOwners(ctx context.Context, gh ghapi.Client, b noReviewBranch) *codeowners.File {
	c.mu.Lock()
	at := c.ownersAt[b.key()]
	c.mu.Unlock()
	try := codeowners.Paths
	if at != "" {
		// where it was last time first; a 404 there looks again
		try = append([]string{at}, codeowners.Paths...)
	}
	seen := map[string]bool{}
	for _, p := range try {
		if seen[p] {
			continue
		}
		seen[p] = true
		data, _, err := gh.FileContents(ctx, b.repo, p, b.base)
		if err != nil {
			if e, ok := ghapi.AsError(err); ok && e.Status == http.StatusNotFound {
				continue
			}
			return nil // can't tell
		}
		c.mu.Lock()
		if c.ownersAt == nil {
			c.ownersAt = map[string]string{}
		}
		c.ownersAt[b.key()] = p
		c.mu.Unlock()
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

// is reports whether pr needs no review: the last refresh worked it out
// for this head, and nothing since says a code owner is owed.
func (c *noReviewCache) is(pr *model.PR) bool {
	if c == nil || !noReviewCandidate(pr) {
		return false
	}
	// a branch that blocks the merge on a code owner's review with
	// every check in has the last word over the reading of CODEOWNERS
	if strings.HasPrefix(pr.BlockedWhy, "needs a code owner") {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.verdict[noReviewPRKey(pr)+"@"+pr.HeadRefOid]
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
