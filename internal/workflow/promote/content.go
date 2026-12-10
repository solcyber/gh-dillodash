package promote

import (
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// Content proof. Staging takes changes as new commits (a squash, a
// cherry-pick, a bot's own PR into staging), so a first-tier merge
// commit never becomes an ancestor of staging, and a change that no
// staging PR names would stay "on <first>" for good. What a tier holds
// is its files: a first-tier change whose every path already reads on
// staging as it reads after the change has nothing left to promote.
// The same reading tells when a staging PR names a change it does not
// carry ("#12 is not part of this unit").
//
// Every answer here errs toward listing: a path list that is not whole
// (more than one read returns, or a rename whose old path is not in
// it), a blob not read, or a tip not known leaves the change where the
// links put it.

// pathsOf is f's changed paths when they are known whole (an empty list
// is a change with no net diff, such as a back-merge of what the tier
// already has: nothing to promote). Nothing is asked unless staging's tip and f's merge
// commit are known, so a repo whose tips aren't read costs nothing.
func pathsOf(in Inputs, f *model.PR) ([]string, bool) {
	if in.Paths == nil || in.Blob == nil || in.StageHead == "" || mergeOid(f) == "" {
		return nil, false
	}
	paths, ok := in.Paths(f)
	if !ok {
		return nil, false
	}
	return paths, true
}

// blob reads expression rev:path; known false when it was not read.
func blob(in Inputs, rev, path string) (string, bool) {
	if rev == "" {
		return "", false
	}
	return in.Blob(rev + ":" + path)
}

// absent reports that staging never received first-tier change f:
// on every path f changed, staging's tip holds what the first tier held
// before f merged, and f did change at least one of them. A staging PR
// whose body alone names f ("#12 is not part of this unit", "after
// #12") does not carry it then.
func absent(in Inputs, f *model.PR) bool {
	paths, ok := pathsOf(in, f)
	merge := mergeOid(f)
	if !ok {
		return false
	}
	// every blob is asked, even after one decides: the prefetch's dry run
	// (which answers "not read" for what it hasn't read) then reads them
	// all in one round, not one per round
	proven, changed := true, false
	for _, p := range paths {
		before, ok1 := blob(in, merge+"^1", p)
		after, ok2 := blob(in, merge, p)
		stage, ok3 := blob(in, in.StageHead, p)
		if !ok1 || !ok2 || !ok3 {
			proven = false
			continue
		}
		if before != after {
			changed = true
		}
		if stage != before {
			proven = false
		}
	}
	return proven && changed
}

// carried reports that staging already holds first-tier change f: on
// every path f changed, staging's tip reads as f left it (its merge
// commit), or as the first tier's tip reads it when that tip contains f
// (a later first-tier change to the same file that went to staging
// too). A path that names nothing after f counts only when it named
// something before f (f deleted it): GitHub answers "nothing" alike for
// a path not there and for one it cannot read (a submodule, a commit it
// doesn't have).
func carried(in Inputs, f *model.PR) bool {
	paths, ok := pathsOf(in, f)
	merge := mergeOid(f)
	if !ok {
		return false
	}
	proven := true
	tipAsked, tipHasAsked, tipHas := false, false, false
	tipOid, tipKnown := "", false
	for _, p := range paths {
		stage, ok1 := blob(in, in.StageHead, p)
		after, ok2 := blob(in, merge, p)
		if !ok1 || !ok2 {
			proven = false
			continue
		}
		if after == "" {
			before, ok := blob(in, merge+"^1", p)
			if !ok || before == "" {
				proven = false
				continue
			}
		}
		if stage == after {
			continue
		}
		// the first tier's tip, read only now that a path needs it
		if !tipAsked {
			tipAsked = true
			if in.FirstTip != nil {
				tipOid, tipKnown = in.FirstTip()
			}
		}
		if !tipKnown || tipOid == "" {
			proven = false
			continue
		}
		tip, ok3 := blob(in, tipOid, p)
		if !ok3 || stage != tip {
			proven = false
			continue
		}
		// the tip counts only when it holds f: a tip read before f merged
		// would match a staging that never had f. Asked once, and only
		// when the files match.
		if !tipHasAsked {
			tipHasAsked = true
			tipHas = in.Contains != nil && in.Contains(merge, tipOid)
		}
		if !tipHas {
			proven = false
		}
	}
	return proven
}

// carriedToProd reports that production reads as staging does on every
// path carried change f changed: f is released.
func carriedToProd(in Inputs, f *model.PR) bool {
	paths, ok := pathsOf(in, f)
	if !ok || in.ProdHead == "" {
		return false
	}
	proven := true
	for _, p := range paths {
		stage, ok1 := blob(in, in.StageHead, p)
		prod, ok2 := blob(in, in.ProdHead, p)
		if !ok1 || !ok2 || stage != prod {
			proven = false
		}
	}
	return proven
}

// twinHeads is the staging branch names a bot's twin of first-tier
// branch head could have: head with one of its path segments equal to
// the first tier's name changed to staging's. A bot that opens one PR
// per target branch names them alike ("deps/npm/<first>/lib-2" beside
// "deps/npm/<stage>/lib-2"). The first segment never counts: a branch
// named for the tier itself is a whole-tier promotion.
func twinHeads(head, first, stage string) []string {
	if first == "" || stage == "" || first == stage {
		return nil
	}
	segs := strings.Split(head, "/")
	var out []string
	for i := 1; i < len(segs)-1; i++ {
		if segs[i] != first {
			continue
		}
		twin := append([]string(nil), segs...)
		twin[i] = stage
		out = append(out, strings.Join(twin, "/"))
	}
	return out
}

// twinWindow is how far apart a bot opens the two PRs of one update: a
// staging PR on the twin branch opened further from f than this is
// another update that reused the branch name.
const twinWindow = 6 * time.Hour

// twinOf is the staging PR that is first-tier change f's twin: same
// author, branch named as twinHeads says, opened within twinWindow of f.
// Several: the one opened nearest f.
func twinOf(f *model.PR, stage []*model.PR, in Inputs) *model.PR {
	if f.Author.Login == "" {
		return nil
	}
	names := twinHeads(f.HeadRefName, in.First, in.Stage)
	if len(names) == 0 {
		return nil
	}
	gap := func(s *model.PR) time.Duration {
		d := s.CreatedAt.Sub(f.CreatedAt)
		if d < 0 {
			d = -d
		}
		return d
	}
	var best *model.PR
	for _, s := range stage {
		if s.Author.Login != f.Author.Login || s.CreatedAt.IsZero() || f.CreatedAt.IsZero() || gap(s) > twinWindow {
			continue
		}
		for _, n := range names {
			if s.HeadRefName == n && (best == nil || gap(s) < gap(best)) {
				best = s
			}
		}
	}
	return best
}
