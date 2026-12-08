package releasepr

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// A set's cancels go out one per slot; when a later one fails, the
// status line says which went out before it and which were never sent.
func TestSetSlotCancelReportsPartialSuccess(t *testing.T) {
	patchNow(t, utc(1, 0))
	w, app := newWF(t, true)
	a := makeRelease(relOpts{number: 124, repo: portal})
	b := makeRelease(relOpts{number: 158, repo: etl})
	c := makeRelease(relOpts{number: 159, repo: etl})
	app.States = map[string]any{WindowName: itemsStub{
		"web-portal#124": {ID: "rel:web-portal#124", Flag: "scheduled", Issue: 20},
		"etl-jobs#158":   {ID: "rel:etl-jobs#158", Flag: "scheduled", Issue: 20},
		"etl-jobs#159":   {ID: "rel:etl-jobs#159", Flag: "scheduled", Issue: 20},
	}}
	app.Confirms = []bool{true}
	posts := 0
	app.Fake.BeforeOp = func(op string) {
		if op != "comment" {
			return
		}
		posts++
		if posts == 2 {
			app.Fake.Mutate(func() { app.Fake.Fail["comment"] = &ghapi.Error{Status: 422, Message: "Unprocessable"} })
		}
	}
	w.offerSetSlotCancel(app, []setMember{{pr: a}, {pr: b}, {pr: c}})
	if got := comments(app); len(got) != 1 || got[0] != "/window-cancel rel:web-portal#124" {
		t.Fatalf("the first cancel only: %q", got)
	}
	l := app.Last()
	for _, want := range []string{"posted /window-cancel rel:web-portal#124 on #20", "/window-cancel rel:etl-jobs#158 on #20", "NOT posted", "stopped before /window-cancel rel:etl-jobs#159 on #"} {
		if !strings.Contains(l, want) {
			t.Errorf("status %q lacks %q", l, want)
		}
	}
}

// A manifest item id is spliced into a posted cancel only when it is a
// well-formed rel: id of that same release; anything else is rebuilt
// from the PR.
func TestSlotCancelIDFromTheManifestIsChecked(t *testing.T) {
	patchNow(t, utc(1, 0))
	for _, id := range []string{
		"rel:etl-jobs#158\n/approve 0123abcd",
		"rel:web-portal#42",
		"rel:etl-jobs#158 /window-release",
	} {
		w, app := newWF(t, true)
		pr := approved(makeRelease(relOpts{number: 158, repo: etl}), "alice")
		app.States = map[string]any{WindowName: itemsStub{"etl-jobs#158": {ID: id, Flag: "scheduled", Issue: 20}}}
		app.Confirms = []bool{true}
		w.offerSlotCancel(app, pr)
		if got := comments(app); len(got) != 1 || got[0] != "/window-cancel rel:etl-jobs#158" {
			t.Errorf("id %q: posted %q, want the id built from the PR", id, got)
		}

		w, app = newWF(t, true)
		app.States = map[string]any{WindowName: itemsStub{"etl-jobs#158": {ID: id, Flag: "scheduled", Issue: 20}}}
		app.Confirms = []bool{true}
		w.offerSetSlotCancel(app, []setMember{{pr: pr}})
		if got := comments(app); len(got) != 1 || got[0] != "/window-cancel rel:etl-jobs#158" {
			t.Errorf("set, id %q: posted %q, want the id built from the PR", id, got)
		}
	}
	// a well-formed id with its owner is kept as the manifest wrote it
	w, app := newWF(t, true)
	app.States = map[string]any{WindowName: itemsStub{"etl-jobs#158": {ID: "rel:acme/etl-jobs#158", Flag: "scheduled", Issue: 20}}}
	app.Confirms = []bool{true}
	w.offerSlotCancel(app, &model.PR{Repo: etl, Number: 158})
	if got := comments(app); len(got) != 1 || got[0] != "/window-cancel rel:acme/etl-jobs#158" {
		t.Errorf("the manifest's own id: %q", got)
	}
}
