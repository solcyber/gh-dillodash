package releasepr

import (
	"context"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// A release cut by hand minutes after the same repo's release merged
// (the merged one still inside the keep, labeled by the window; the new
// one with no labels and no reviews yet) lists beside it, and a PR GitHub
// answered for in part lists too, with a warning that says so.
func TestNewReleaseBesideJustMergedOneAndAPartialRead(t *testing.T) {
	patchNow(t, utc(4, 0))
	w, app := newWF(t, true)
	merged := mergedRelease()
	merged.Repo, merged.Number = portal, 60
	at := utc(3, 45)
	merged.MergedAt = &at
	merged.Labels.Nodes = []model.Label{{Name: "window:applied"}}
	merged.Set(ExtRel, nil)
	next := makeRelease(relOpts{number: 61, author: "infra-bot"})
	next.HeadRefName, next.Title = "release/2026-10-28", "Release 2026-10-28"
	next.CreatedAt, next.UpdatedAt = utc(3, 59), utc(3, 59)
	next.Set(ExtRel, nil)
	partial := makeRelease(relOpts{number: 62})
	partial.ReadInPart = "Resource not accessible"
	partial.Set(ExtRel, nil)
	app.Fake.Releases = map[model.Repo]ghapi.ReleaseRepo{
		portal: {PRs: []*model.PR{next, merged, partial}, ProdOid: "m", StageOid: "s",
			Unreadable: []ghapi.Unread{{Number: 63, Why: "Timeout"}}},
	}
	s, warns, _ := w.Refresh(context.Background(), app.Fake, nil, nil, nil)
	st := s.(*State)
	w.Apply(app, st)
	var got []int
	for _, r := range w.Sections(app, nil, "alice") {
		if pr, ok := r.Item.(*model.PR); ok && r.Kind == RowRelease {
			got = append(got, pr.Number)
		}
	}
	has := map[int]bool{}
	for _, n := range got {
		has[n] = true
	}
	if !has[60] || !has[61] || !has[62] {
		t.Errorf("the kept merged release, the new one and the one read in part all list: %v", got)
	}
	all := strings.Join(warns, "\n")
	if !strings.Contains(all, "web-portal: GitHub read #62 in part (Resource not accessible): it lists without its checks, reviews or merge state") {
		t.Errorf("the PR read in part is named in a warning: %v", warns)
	}
	if !strings.Contains(all, "web-portal: GitHub would not read #63 into main (Timeout): not listed") {
		t.Errorf("a PR not read at all is counted: %v", warns)
	}
	if strings.Contains(all, "#61") || strings.Contains(all, "#60") {
		t.Errorf("rows read whole draw no warning: %v", warns)
	}
	// the row says so, it is the viewer's move to look on GitHub, and a
	// set approve leaves it out
	if got := w.kindChipText(partial); got != ChipReadInPart {
		t.Errorf("the kind chip: %q", got)
	}
	if tn := w.turn(app, partial); tn.Kind != workflow.TurnYou || tn.Key != "o" || !strings.Contains(tn.Verb, "read in part") {
		t.Errorf("the turn: %+v", tn)
	}
	if why := w.setExcludes(app, partial, "alice"); !strings.Contains(why, "read in part") {
		t.Errorf("the set leaves it out: %q", why)
	}
}

// The warnings are read from the listed rows only (a row merged before
// the keep is dropped and says nothing); PRs not read at all are named
// by number, or counted when a number is missing.
func TestPartialWarningsCountOnlyListedRows(t *testing.T) {
	if got := partialWarnings(portal, nil, nil, "main"); len(got) != 0 {
		t.Errorf("nothing: %v", got)
	}
	got := partialWarnings(portal, nil, []ghapi.Unread{{Why: "a"}, {Number: 9, Why: "a"}}, "main")
	if len(got) != 1 || got[0] != "web-portal: GitHub would not read 2 PRs into main (a): not listed" {
		t.Errorf("a count when a number is missing, one reason once: %v", got)
	}
}

func TestApproveQuestionsWarnOnAPartialRead(t *testing.T) {
	w, _ := newWF(t, true)
	pr := makeRelease(relOpts{})
	if partialWarning(pr) != "" {
		t.Error("a PR read whole: no warning")
	}
	pr.ReadInPart = "Resource not accessible"
	if warn := w.blockedWarning(pr); !strings.Contains(warn, "GitHub read it in part (Resource not accessible)") || !strings.Contains(warn, "check them on GitHub first") {
		t.Errorf("the NOW question warns: %q", warn)
	}
}

// Its progress still wins over "read in part", a merged release keeps its
// deploy chip, and the author's own or a draft is not the viewer's move.
func TestReadInPartYieldsToWhatIsKnown(t *testing.T) {
	w, app := newWF(t, true)
	merged := mergedRelease()
	merged.ReadInPart = "Timeout"
	if got := w.kindChipText(merged); got == ChipReadInPart {
		t.Errorf("a merged release keeps its own chip: %q", got)
	}
	mine := makeRelease(relOpts{author: "alice"})
	mine.ReadInPart = "Timeout"
	if tn := w.turn(app, mine); tn.Kind == workflow.TurnYou {
		t.Errorf("your own release is not your move: %+v", tn)
	}
	other := makeRelease(relOpts{kind: KindOther})
	other.ReadInPart = "Timeout"
	if tn := w.turn(app, other); tn.Kind == workflow.TurnYou {
		t.Errorf("a PR that is no release is not your move: %+v", tn)
	}
}
