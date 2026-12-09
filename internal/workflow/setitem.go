package workflow

import "github.com/solcyber/gh-dillodash/internal/model"

// SetItem is what a set approve (A on marked rows) posts on one PR
// besides its review: a workflow's command, "" when the review is all it
// gets, and a note the confirm shows beside it.
type SetItem struct {
	// Command is the exact comment to post ("" for none).
	Command string
	// What names the command in messages ("/approve").
	What string
	// Note says what the command does ("queues for tonight's 22:00
	// window", "applies at once").
	Note string
	// Reviewed: the viewer's review already stands on the head, so only
	// the command posts.
	Reviewed bool
}

// AlreadyApproved is SetItem's why for a PR whose review by the viewer
// already stands on its head with nothing left to post: the set drops
// its mark instead of keeping it for a retry that has nothing to do.
const AlreadyApproved = "already approved by you for this head"

// SetApprover is a workflow whose PRs can join a set approve. SetItem
// works out, with no question, what it would post on pr, and refuses
// (why) anything that needs one: a choice, a typed count, a reason.
type SetApprover interface {
	// SetItem: mine is false when pr is not this workflow's (the core
	// then gives it a review alone); why is set when it is, and can't
	// join a set ("approve it alone: it destroys 2").
	SetItem(app App, pr, listed *model.PR) (item SetItem, mine bool, why string)
	// SetPosted is told the command posted on pr, and how the review
	// after it went (nil: approved, or it stood already).
	SetPosted(app App, pr *model.PR, item SetItem, reviewErr error)
}

// SetItem asks the workflows, in order, which one's pr is: the first
// that says mine decides. A release PR is never a member (its own set
// approves it: why says so). owner is nil when no workflow claims it.
func (s *Set) SetItem(app App, pr, listed *model.PR) (item SetItem, owner SetApprover, why string) {
	if s == nil {
		return SetItem{}, nil, ""
	}
	if s.ReleaseShaped(pr) || s.ReleaseShaped(listed) {
		return SetItem{}, nil, "a release — its own A approves it with its set"
	}
	for _, w := range s.Items {
		a, ok := w.(SetApprover)
		if !ok {
			continue
		}
		if it, mine, why := a.SetItem(app, pr, listed); mine {
			return it, a, why
		}
	}
	return SetItem{}, nil, ""
}
