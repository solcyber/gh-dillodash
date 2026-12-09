package releasepr

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
)

// TestRefireReReadsTheHead: firing release-now again for an earlier
// command releases whatever the head is when the lane reads it, like
// posting the command does. A head that moved since you read it, or one
// that can't be read again, fires nothing.
func TestRefireReReadsTheHead(t *testing.T) {
	patchNow(t, utc(14, 0))
	w, app := newWF(t, true)
	pr := makeRelease(relOpts{})
	app.Fake.AnyHead = "pushedafter"
	app.Confirms = []bool{true}
	w.refire(app, pr, "web-portal#42", 77)
	if len(app.Fake.Dispatches) != 0 {
		t.Fatalf("a moved head fires nothing: %v", app.Fake.Dispatches)
	}
	if !logHas(app, "notice", "moved from relsha to pusheda") {
		t.Errorf("says the head moved: %q", app.Log)
	}

	w, app = newWF(t, true)
	pr = makeRelease(relOpts{})
	app.Fake.AnyHead = ""
	app.Fake.Fail = map[string]error{"pr_head": &ghapi.Error{Status: 502, Message: "GitHub 502 Bad Gateway"}}
	app.Confirms = []bool{true}
	w.refire(app, pr, "web-portal#42", 77)
	if len(app.Fake.Dispatches) != 0 {
		t.Fatalf("an unread head fires nothing: %v", app.Fake.Dispatches)
	}
	if !logHas(app, "notice", "couldn't re-read") {
		t.Errorf("says the head could not be read: %q", app.Log)
	}

	w, app = newWF(t, true)
	pr = makeRelease(relOpts{})
	app.Confirms = []bool{true}
	w.refire(app, pr, "web-portal#42", 77)
	if len(app.Fake.Dispatches) != 1 {
		t.Fatalf("an unchanged head fires: %v %q", app.Fake.Dispatches, app.Log)
	}
}
