package workflow_test

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// TestPostAmbiguousIgnoresAnEarlierTwin: after a timed-out post, an
// identical comment from minutes before the post began (the same /attend
// earlier in the night) is not this post landing.
func TestPostAmbiguousIgnoresAnEarlierTwin(t *testing.T) {
	app := wftest.New(config.Default(), "alice")
	id := model.Ident{Repo: postRepo, Number: 7}
	app.Fake.Fail["comment"] = &ghapi.Error{Message: "timed out"}
	app.Fake.Comments = map[model.Ident][]model.Comment{id: {{ID: 41, Author: model.Actor{Login: "alice"}, CreatedAt: clock.Now().Add(-5 * time.Minute), Body: "/attend"}}}
	if got, unsure, err := workflow.Post(app, postRepo, 7, "/attend"); err == nil || unsure || got == 41 {
		t.Errorf("an earlier twin is not this post: id=%d unsure=%v err=%v", got, unsure, err)
	}
}
