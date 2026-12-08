package promote

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// stagePR is a staging PR merged h hours ago with a body.
func stagePR(n int, head, title, body string, h int) *model.PR {
	p := merged(n, "stage", head, title, "s"+itoa(n), 0)
	p.MergedAt = at(time.Duration(h) * time.Hour)
	p.Body = body
	return p
}

// A staging PR links a first-tier change it references in its title or
// body; when several do, the surest wins: P's branch, then a "Promote
// #N" title, then #N in the title, then #N in the body alone. Another
// repo's #N and a longer number never link.
func TestLocateRanksPromotions(t *testing.T) {
	set := ghapi.PromoteSet{
		StageMerged: []*model.PR{
			stagePR(301, "carol/stage-follow", "Fix the banner", "follow-up to #12", 20), // merged first, body only
			stagePR(302, "alice/stage-1716", "Stage: thing (#12)", "", 10),
			stagePR(303, "bob/stage-000256", "Stage: misc", "dev #13", 10),
			stagePR(304, "bob/stage-000257", "chore: promote 000257 to stage", "Stage promotion of acme/web#14", 10),
			stagePR(305, "bob/stage-000258", "Stage: other repo", "see acme/other#15 and other#15", 10),
			stagePR(306, "bob/stage-000259", "Stage: bump (#170)", "", 10),
			stagePR(307, "promote/18-stage", "carry", "", 5),
			stagePR(308, "alice/stage-18", "Promote #18 to stage", "", 15),
			stagePR(309, "alice/stage-18b", "Stage: x (#18)", "", 25),
			stagePR(310, "alice/stage-19", "Promote #19 to stage: y", "", 5),
			stagePR(311, "alice/stage-19b", "Stage: y (#19)", "", 25),
		},
	}
	for _, n := range []int{12, 13, 14, 15, 17, 18, 19} {
		set.FirstMerged = append(set.FirstMerged, merged(n, "dev", "feat/"+itoa(n), "change", "d"+itoa(n), 40))
	}
	units := make([]int, 0, len(set.StageMerged))
	for _, p := range set.StageMerged {
		units = append(units, p.Number)
	}
	_, ahead, _ := StageOrder(compare(units...))
	in := Inputs{Repo: web, First: "dev", Stage: "stage", Prod: "main", Set: set, BranchPrefix: "promote/",
		Units: units, Ahead: ahead, AheadOK: true}
	changes, _ := Locate(in)
	promo := map[int]int{}
	for _, c := range changes {
		if c.First == nil {
			continue
		}
		promo[c.First.Number] = 0
		if c.Promo != nil {
			promo[c.First.Number] = c.Promo.Number
		}
	}
	for n, want := range map[int]int{
		12: 302, // "(#12)" in a title beats an earlier body-only "follow-up to #12"
		13: 303, // "dev #13" in the body, the only candidate
		14: 304, // acme/web#14 is this repo's
		15: 0,   // another repo's #15
		17: 0,   // #170 is not #17
		18: 307, // P's branch beats a "Promote #18" title and a "(#18)" title
		19: 310, // a "Promote #19" title beats a "(#19)" title
	} {
		if got, ok := promo[n]; !ok || got != want {
			t.Errorf("#%d promoted by #%d (listed %v), want #%d", n, got, ok, want)
		}
	}
}

// P on a promotion re-reads it and refuses one retargeted off staging;
// the merge confirm names the PR's title, not only its number.
func TestMergePromotionChecksTheBase(t *testing.T) {
	w, app := newWF(t)
	listed := open(306, "stage", "promote/203-stage", "Promote #203 to stage: c", "h306", 1)
	now := *listed
	now.BaseRefName, now.MergeStateStatus = "main", "CLEAN"
	app.Fake.PRs = map[model.Ident]*model.PR{listed.Ident(): &now}
	selectChange(app, &Change{Repo: web, First: merged(203, "dev", "feat/c", "c", "d203", 3), Promo: listed, Where: Promoting})
	app.Confirms = []bool{true}
	w.doPromote(app)
	if len(app.Fake.Merges) != 0 || !strings.Contains(app.Last(), "merges into main now") {
		t.Fatalf("a retargeted PR is not merged: merges %+v; log %v", app.Fake.Merges, app.Log)
	}

	now.BaseRefName = "stage"
	app.Confirms = []bool{true}
	w.doPromote(app)
	if len(app.Fake.Merges) != 1 {
		t.Fatalf("merges %+v; log %v", app.Fake.Merges, app.Log)
	}
	if q := app.Questions[len(app.Questions)-1]; !strings.Contains(q, `"Promote #203 to stage: c"`) {
		t.Errorf("the confirm names the title: %q", q)
	}
}
