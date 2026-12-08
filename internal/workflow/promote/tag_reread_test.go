package promote

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// A tag write that fails ambiguously re-reads the unit's tags: landed,
// the flip goes on (the old tag goes); not landed, the status says what
// the unit carries instead of "as they were" unchecked.
func TestTagAmbiguousFailureRereads(t *testing.T) {
	w, app := newWF(t)
	selectChange(app, stageUnit("hold", "success"))
	app.Fake.Tags = map[model.Repo][]string{web: {"hold/301"}}
	app.Fake.BeforeOp = func(op string) { // the tag lands, then the answer is lost
		if op == "create_tag" {
			app.Fake.Mutate(func() { app.Fake.Tags[web] = append(app.Fake.Tags[web], "go/301") })
		}
	}
	app.Fake.Fail = map[string]error{"create_tag": &ghapi.Error{Status: 502, Message: "Bad Gateway"}}
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{"go"}, []bool{true}
	w.doPromote(app)
	var deleted bool
	for _, c := range app.Fake.Calls {
		if c.Op == "delete_ref" && c.Ref == "tags/hold/301" {
			deleted = true
		}
	}
	if !deleted || strings.Contains(strings.Join(app.Log, "\n"), "as they were") {
		t.Errorf("a landed tag finishes the flip: calls %+v log %v", app.Fake.Calls, app.Log)
	}
}

// A flip worked out from a stale list (untagged, while the unit carries
// hold now) writes nothing: it would leave go beside hold.
func TestTagFlipRereadsBeforeWriting(t *testing.T) {
	w, app := newWF(t)
	w.cfg.TagByHand = true
	selectChange(app, stageUnit("", "success"))
	app.Fake.Tags = map[model.Repo][]string{web: {"hold/301"}}
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{"go"}, []bool{true}
	w.doPromote(app)
	if len(app.Fake.CallsFor("create_tag")) != 0 {
		t.Fatalf("no tag on a stale read: calls %+v log %v", app.Fake.Calls, app.Log)
	}
	if !strings.Contains(app.Last(), "tagged hold/301 now") {
		t.Errorf("says what it carries: %q", app.Last())
	}
}
