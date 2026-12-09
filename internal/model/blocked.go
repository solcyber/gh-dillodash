package model

import (
	"fmt"
	"strings"
	"time"
)

// BranchRules is what a base branch asks of a PR before it merges, as
// far as GitHub's rules for the branch say: the required checks, the
// approvals, a code owner's review. Known is false when the rules could
// not be read, and then nothing is concluded from them.
type BranchRules struct {
	Known          bool
	RequiredChecks []string
	Approvals      int
	CodeOwner      bool
	// ReviewersByPath: a pull_request rule names required reviewers
	// for file patterns (a team's approval on matching files), which
	// neither Approvals nor CODEOWNERS shows.
	ReviewersByPath bool
}

// BlockedWhy says what stands between a blocked PR and its merge, from
// the branch's rules and the PR's own checks and reviews: the first
// required check that failed, is still running or never reported, else
// the review the rules ask for and the PR lacks. "" when the rules are
// unknown or nothing they ask for is missing (the block is something
// else: a deployment, a signature, a conversation).
func BlockedWhy(pr *PR, rules BranchRules) string {
	why, _ := blocked(pr, rules)
	return why
}

// BlockedState is BlockedWhy and, when all a blocked PR waits for is
// required checks still running (none failed, every one read and none
// missing, no review lacking), the earliest start among them; zero
// otherwise, or when a running check's start is not known (a commit
// status carries none).
func BlockedState(pr *PR, rules BranchRules) (why string, runningSince time.Time) {
	return blocked(pr, rules)
}

func blocked(pr *PR, rules BranchRules) (string, time.Time) {
	if pr == nil || !rules.Known {
		return "", time.Time{}
	}
	var ro *Rollup
	if c := pr.Commits.Last(); c != nil {
		ro = c.Rollup
	}
	state := map[string]string{}      // check name -> failed | running | passed
	started := map[string]time.Time{} // a running check's earliest start (zero: not known)
	// a check is called missing only when the whole list of checks was
	// read: with no rollup at all (a token that can't see it, a query
	// that didn't ask) or a list past its page, absence proves nothing
	whole := false
	if ro != nil {
		whole = ro.Contexts.TotalCount <= len(ro.Contexts.Nodes)
		for _, c := range ro.Contexts.Nodes {
			name, st := c.Name, ""
			if c.Typename == "StatusContext" || name == "" {
				name = c.Context
				switch c.State {
				case "SUCCESS":
					st = "passed"
				case "PENDING", "EXPECTED":
					st = "running"
				default:
					st = "failed"
				}
			} else {
				switch {
				case c.Status != "" && c.Status != "COMPLETED":
					st = "running"
				case c.Conclusion == "SUCCESS" || c.Conclusion == "NEUTRAL" || c.Conclusion == "SKIPPED":
					st = "passed"
				default:
					st = "failed"
				}
			}
			if st == "running" {
				if t := c.StartedAt; c.Typename != "StatusContext" && !t.IsZero() {
					if s, ok := started[name]; !ok || (!s.IsZero() && t.Before(s)) {
						started[name] = t
					}
				} else {
					started[name] = time.Time{} // a start not known
				}
			}
			// two runs of one name (two workflows, two events, a re-run)
			// that disagree: which one the rule reads is not knowable
			// from here, so that check is left out of every claim
			switch prev := state[name]; {
			case prev == "":
				state[name] = st
			case prev != st:
				state[name] = "mixed"
			}
		}
	}
	var failed, running, missing []string
	for _, name := range rules.RequiredChecks {
		switch state[name] {
		case "failed":
			failed = append(failed, name)
		case "running":
			running = append(running, name)
		case "":
			// past the page of checks that was read, absence proves nothing
			if whole {
				missing = append(missing, name)
			}
		}
	}
	quote := func(names []string) string {
		for i, n := range names {
			names[i] = `"` + n + `"`
		}
		if len(names) > 2 {
			return fmt.Sprintf("%s and %d more", strings.Join(names[:2], ", "), len(names)-2)
		}
		return strings.Join(names, " and ")
	}
	check := func(names []string) string {
		if len(names) == 1 {
			return "required check " + quote(names)
		}
		return "required checks " + quote(names)
	}
	var since time.Time // all it waits for is a running check: the earliest start
	// past the page of checks read, an absent required check may be the
	// one missing: then nothing says the running ones are all it waits for
	if whole && len(failed) == 0 && len(running) > 0 && len(missing) == 0 {
		for _, name := range running {
			t := started[name]
			if t.IsZero() {
				since = time.Time{}
				break
			}
			if since.IsZero() || t.Before(since) {
				since = t
			}
		}
	}
	switch {
	case len(failed) > 0:
		return check(failed) + " failed", time.Time{}
	case len(running) > 0:
		if !since.IsZero() && reviewWhy(pr, rules, whole) != "" {
			since = time.Time{} // a review is lacking too
		}
		if len(running) == 1 {
			return check(running) + " is still running", since
		}
		return check(running) + " are still running", since
	case len(missing) > 0:
		if len(missing) == 1 {
			return check(missing) + " hasn't reported", time.Time{}
		}
		return check(missing) + " haven't reported", time.Time{}
	}
	return reviewWhy(pr, rules, whole), time.Time{}
}

// reviewWhy is the review the branch's rules ask for and the PR lacks,
// "" when none is.
func reviewWhy(pr *PR, rules BranchRules, whole bool) string {
	// the reviews, by GitHub's own verdict where it gives one: once it
	// says approved, no review is the block, whatever else is
	approved, changes := false, ""
	for _, r := range pr.Opinions.Nodes {
		switch r.State {
		case "APPROVED":
			approved = true
		case "CHANGES_REQUESTED":
			if changes == "" {
				changes = r.Author.Login
			}
		}
	}
	switch pr.ReviewDecision {
	case "APPROVED":
		return ""
	case "CHANGES_REQUESTED":
		if changes != "" {
			return "changes requested by " + changes
		}
		return "changes requested"
	case "REVIEW_REQUIRED":
		switch {
		case rules.Approvals > 1:
			return fmt.Sprintf("needs %d approvals", rules.Approvals)
		case rules.CodeOwner && rules.Approvals == 0:
			return "needs a code owner's review"
		default:
			return "needs an approval"
		}
	}
	// no verdict: a branch that asks for no approving review reports
	// none, even when it asks for a code owner's. Then a review is named
	// only when nobody approved and every required check is known to be
	// in, so a check can't be the block instead.
	switch {
	case changes != "":
		return "changes requested by " + changes
	case rules.CodeOwner && !approved && (whole || len(rules.RequiredChecks) == 0):
		return "needs a code owner's review"
	}
	return ""
}
