package promote

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestTagFlipKeepsAHoldWhenTheDeleteFails: the new tag goes on first; if
// deleting the old one then fails, the unit carries both (which reads
// held) and the status line says so, instead of an untagged unit and a
// bare "failed".
func TestTagFlipKeepsAHoldWhenTheDeleteFails(t *testing.T) {
	w, app := newWF(t)
	selectChange(app, stageUnit("go", "success"))
	app.Fake.Tags = map[model.Repo][]string{web: {"go/301"}}
	app.Fake.Fail = map[string]error{"delete_ref": &ghapi.Error{Status: 500, Message: "GitHub 500"}}
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{"hold"}, []bool{true}
	w.doPromote(app)
	if c := app.Fake.Calls; len(c) == 0 || c[0].Op != "create_tag" || c[0].Ref != "hold/301" {
		t.Fatalf("hold goes on first: %+v", c)
	}
	last := app.Last()
	if !strings.Contains(last, "tagged hold/301, but deleting go/301 failed") || !strings.Contains(last, "reads held") || !strings.Contains(last, "changes nothing") {
		t.Errorf("status: %q", last)
	}
}

// TestHalfFlipToGoFinishes: a flip to go whose delete of hold failed left
// both tags (which reads held); P again finds go already there and
// finishes by deleting hold, instead of stopping at "already exists".
func TestHalfFlipToGoFinishes(t *testing.T) {
	w, app := newWF(t)
	selectChange(app, stageUnit("hold", "success"))
	app.Fake.Tags = map[model.Repo][]string{web: {"go/301", "hold/301"}}
	app.Fake.Fail = map[string]error{"create_tag": &ghapi.Error{Status: 422, Message: "Reference already exists"}}
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{"go"}, []bool{true}
	w.doPromote(app)
	var deleted bool
	for _, c := range app.Fake.Calls {
		if c.Op == "delete_ref" && c.Ref == "tags/hold/301" {
			deleted = true
		}
	}
	if !deleted {
		t.Errorf("hold/301 deleted: calls %+v log %v", app.Fake.Calls, app.Log)
	}
}
