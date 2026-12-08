package workflow_test

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// TestPostAmbiguousOldTwin: after a timed-out post, an identical comment
// that was on the thread before the post (a re-posted /approve) is not
// the new post; one that appeared since is.
func TestPostAmbiguousOldTwin(t *testing.T) {
	app := wftest.New(config.Default(), "alice")
	id := model.Ident{Repo: postRepo, Number: 124}
	old := model.Comment{ID: 41, Author: model.Actor{Login: "alice"}, CreatedAt: clock.Now(), Body: "/approve x"}
	app.Fake.Comments = map[model.Ident][]model.Comment{id: {old}}
	app.Fake.Fail["comment"] = &ghapi.Error{Message: "timed out"}
	if got, unsure, err := workflow.Post(app, postRepo, 124, "/approve x"); err == nil || unsure || got != 0 {
		t.Errorf("an old twin is not the post: id=%d unsure=%v err=%v, want NOT posted", got, unsure, err)
	}

	app.Fake.BeforeOp = func(op string) {
		if op == "comment" {
			app.Fake.Mutate(func() {
				app.Fake.Comments[id] = []model.Comment{old, {ID: 42, Author: model.Actor{Login: "alice"}, CreatedAt: clock.Now(), Body: "/approve x"}}
			})
		}
	}
	if got, unsure, err := workflow.Post(app, postRepo, 124, "/approve x"); err != nil || unsure || got != 42 {
		t.Errorf("the new one is the post: id=%d unsure=%v err=%v, want 42", got, unsure, err)
	}

	// the first read failed: a match can't be told from an old twin
	app.Fake.Comments[id] = []model.Comment{old}
	reads := 0
	app.Fake.BeforeOp = func(op string) {
		if op == "comments" {
			reads++
			app.Fake.Mutate(func() {
				if reads == 1 {
					app.Fake.Fail["comments"], app.Fake.Fail["issue_detail"] = &ghapi.Error{Message: "timed out"}, &ghapi.Error{Message: "timed out"}
				} else {
					delete(app.Fake.Fail, "comments")
				}
			})
		}
	}
	if got, unsure, err := workflow.Post(app, postRepo, 124, "/approve x"); err == nil || !unsure || got != 0 {
		t.Errorf("unchecked baseline: id=%d unsure=%v err=%v, want may have posted", got, unsure, err)
	}
}
