package releasepr

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// A /release-now typed by someone who is neither an approver of the
// release, the viewer, nor a bot does not count: the release is not on
// its way, and A does not offer a dispatch naming that comment. An
// approver's does, and the dispatch confirm names its author.
func TestNowCommandCountsOnlyFromApprovers(t *testing.T) {
	patchNow(t, utc(14, 0))
	w, app := newWF(t, true)
	pr := approved(makeRelease(relOpts{number: 124}), "alice")
	pr.Opinions.Nodes = append(pr.Opinions.Nodes, model.Review{Author: model.Actor{Login: "bob"}, State: "APPROVED"})
	posted := utc(13, 50)
	cmd := `/release-now "` + reason + `"`
	w.mu.Lock()
	tr := w.trackFor(pr, true, posted)
	tr.comments = []model.Comment{{ID: 555, Author: model.Actor{Login: "carol"}, CreatedAt: posted, Body: cmd}}
	tr.set(w.derive(pr, tr, utc(14, 0)))
	w.mu.Unlock()
	if w.inFlight(pr) {
		t.Error("a stranger's command is not the release on its way")
	}
	if id, _, ok := w.unpicked(pr, utc(14, 0)); ok {
		t.Errorf("a stranger's command is offered for a dispatch: comment %d", id)
	}

	w.mu.Lock()
	tr.comments = append(tr.comments, model.Comment{ID: 556, Author: model.Actor{Login: "bob"}, CreatedAt: posted, Body: cmd})
	tr.set(w.derive(pr, tr, utc(14, 0)))
	w.mu.Unlock()
	if !w.inFlight(pr) {
		t.Fatal("an approver's command is the release on its way")
	}
	app.Picks, app.Confirms = []int{0}, []bool{true}
	w.Approve(app, pr, nil)
	if d := app.Fake.Dispatches; len(d) != 1 || d[0].Payload["comment_id"] != int64(556) {
		t.Fatalf("the dispatch names bob's comment: %+v (%q)", d, app.Last())
	}
	if q := app.Questions[len(app.Questions)-1]; !strings.Contains(q, "by @bob") {
		t.Errorf("the confirm names the comment's author: %q", q)
	}
}
