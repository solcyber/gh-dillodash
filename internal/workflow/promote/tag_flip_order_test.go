package promote

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
)

// TestTagFlipKeepsAHoldWhenTheDeleteFails: the new tag goes on first; if
// deleting the old one then fails, the unit carries both (which reads
// held) and the status line says so, instead of an untagged unit and a
// bare "failed".
func TestTagFlipKeepsAHoldWhenTheDeleteFails(t *testing.T) {
	w, app := newWF(t)
	selectChange(app, stageUnit("go", "success"))
	app.Fake.Fail = map[string]error{"delete_ref": &ghapi.Error{Status: 500, Message: "GitHub 500"}}
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{"hold"}, []bool{true}
	w.doPromote(app)
	if c := app.Fake.Calls; len(c) == 0 || c[0].Op != "create_tag" || c[0].Ref != "hold/301" {
		t.Fatalf("hold goes on first: %+v", c)
	}
	last := app.Last()
	if !strings.Contains(last, "tagged hold/301, but deleting go/301 failed") || !strings.Contains(last, "reads held") {
		t.Errorf("status: %q", last)
	}
}
