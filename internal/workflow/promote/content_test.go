package promote

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// contentIn is Inputs whose content proof reads paths, blobs, the first
// tier's tip and ancestry from maps: a PR or expression not in them was
// not read.
func contentIn(set ghapi.PromoteSet, paths map[int][]string, blobs map[string]string, tip string, contains map[string]bool) Inputs {
	units := make([]int, 0, len(set.StageMerged))
	for _, p := range set.StageMerged {
		units = append(units, p.Number)
	}
	_, ahead, _ := StageOrder(compare(units...))
	return Inputs{Repo: web, First: "dev", Stage: "stage", Prod: "main", Set: set,
		Units: units, Ahead: ahead, AheadOK: true,
		StageHead: "S", ProdHead: "P",
		FirstTip: func() (string, bool) { return tip, tip != "" },
		Paths: func(p *model.PR) ([]string, bool) {
			v, ok := paths[p.Number]
			return v, ok
		},
		Blob: func(expr string) (string, bool) {
			v, ok := blobs[expr]
			return v, ok
		},
		Contains: func(sha, head string) bool { return contains[sha+"|"+head] },
	}
}

func where(changes []*Change) map[int]Where {
	out := map[int]Where{}
	for _, c := range changes {
		out[c.Number()] = c.Where
	}
	return out
}

// A first-tier change no staging PR names is not listed when staging
// already holds its files: as it left them, or as the first tier's tip
// has them when that tip contains it. Released when production reads
// the same. Anything not proven stays listed.
func TestLocateCarriedByFiles(t *testing.T) {
	set := ghapi.PromoteSet{FirstMerged: []*model.PR{
		merged(12, "dev", "feat/a", "a", "d12", 30), // staging reads as it left a.txt
		merged(13, "dev", "feat/b", "b", "d13", 29), // a later change to b.txt reached staging and production
		merged(14, "dev", "feat/c", "c", "d14", 28), // staging never got c.txt
		merged(15, "dev", "feat/d", "d", "d15", 27), // staging matches a tip that does not hold it
		merged(16, "dev", "feat/e", "e", "d16", 26), // paths not whole
		merged(17, "dev", "feat/f", "f", "d17", 25), // a blob not read
		merged(18, "dev", "feat/g", "g", "d18", 24), // deleted on both
	}}
	paths := map[int][]string{12: {"a.txt"}, 13: {"b.txt"}, 14: {"c.txt"}, 15: {"d.txt"}, 17: {"f.txt"}, 18: {"gone.txt"}}
	blobs := map[string]string{
		"d12:a.txt": "A1", "S:a.txt": "A1", "P:a.txt": "A0",
		"d13:b.txt": "B1", "S:b.txt": "B2", "T:b.txt": "B2", "P:b.txt": "B2",
		"d14:c.txt": "C1", "S:c.txt": "C0", "T:c.txt": "C1",
		"d15:d.txt": "D1", "S:d.txt": "D2", "T:d.txt": "D2",
		"d17:f.txt":      "F1",
		"d18^1:gone.txt": "G0", "d18:gone.txt": "", "S:gone.txt": "", "P:gone.txt": "G0",
	}
	contains := map[string]bool{"d13|T": true, "d14|T": true}
	l := LocateAll(contentIn(set, paths, blobs, "T", contains))
	got := where(l.Changes)
	for _, n := range []int{14, 15, 16, 17} {
		if w, listed := got[n]; !listed || w != OnFirst {
			t.Errorf("#%d: where %v, want listed on the first tier", n, got[n])
		}
	}
	for _, n := range []int{12, 13, 18} {
		if _, listed := got[n]; listed {
			t.Errorf("#%d listed; staging holds its files", n)
		}
	}
	if l.Carried != 2 || l.Released != 1 {
		t.Errorf("carried %d released %d, want 2 and 1", l.Carried, l.Released)
	}
}

// Without staging's tip, or with no content readers at all, nothing is
// proven and nothing is asked.
func TestLocateContentNeedsStagingTip(t *testing.T) {
	set := ghapi.PromoteSet{FirstMerged: []*model.PR{merged(12, "dev", "feat/a", "a", "d12", 30)}}
	asked := 0
	in := contentIn(set, map[int][]string{12: {"a.txt"}}, map[string]string{"d12:a.txt": "A", ":a.txt": "A"}, "T", nil)
	in.StageHead = ""
	in.Paths = func(*model.PR) ([]string, bool) { asked++; return []string{"a.txt"}, true }
	if w, listed := where(changesOf(in))[12]; !listed || w != OnFirst {
		t.Errorf("#12 where %v (listed %v), want on the first tier", w, listed)
	}
	if asked != 0 {
		t.Errorf("paths asked %d times with no staging tip", asked)
	}
	in = Inputs{Repo: web, First: "dev", Stage: "stage", Prod: "main", Set: set, StageHead: "S"}
	if w, listed := where(changesOf(in))[12]; !listed || w != OnFirst {
		t.Errorf("no readers: #12 where %v (listed %v)", w, listed)
	}
}

// changesOf is Locate's changes.
func changesOf(in Inputs) []*Change { c, _ := Locate(in); return c }

// A staging PR whose body alone names a change it says it leaves out
// ("#20 is not part of this unit") does not carry it when the files show
// staging never got it; a body link the files don't disprove, or can't
// read, stands.
func TestLocateBodyMentionDisprovedByFiles(t *testing.T) {
	set := ghapi.PromoteSet{
		StageMerged: []*model.PR{
			stagePR(301, "alice/stage-21", "Stage: thing (#21)", "Promotes #21. #20 is not part of this unit.", 10),
			stagePR(302, "alice/stage-x", "Stage: misc", "carries #22 and #23", 9),
		},
		FirstMerged: []*model.PR{
			merged(20, "dev", "chore/sync", "sync", "d20", 30),
			merged(21, "dev", "feat/a", "a", "d21", 29),
			merged(22, "dev", "feat/b", "b", "d22", 28),
			merged(23, "dev", "feat/c", "c", "d23", 27),
		},
	}
	paths := map[int][]string{20: {"w.yml"}, 22: {"x.txt"}, 23: {"y.txt"}}
	blobs := map[string]string{
		"d20^1:w.yml": "W0", "d20:w.yml": "W1", "S:w.yml": "W0",
		"d22^1:x.txt": "X0", "d22:x.txt": "X1", "S:x.txt": "X1",
	}
	changes, _ := Locate(contentIn(set, paths, blobs, "", nil))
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
	want := map[int]int{20: 0, 21: 301, 22: 302, 23: 302}
	for n, s := range want {
		if p, ok := promo[n]; !ok || p != s {
			t.Errorf("#%d promoted by %d (listed %v), want %d", n, p, ok, s)
		}
	}
}

// A bot that opens the same update into both tiers names the branches
// alike; the staging twin carries the first-tier change. Another
// author, or the tier as the branch's first segment, is no twin.
func TestLocateBotTwin(t *testing.T) {
	bot := model.Actor{Login: "app/updater"}
	devPR := merged(40, "dev", "deps/npm/dev/lib-2", "bump lib", "d40", 30)
	devPR.Author = bot
	twin := stagePR(401, "deps/npm/stage/lib-2", "bump lib", "", 20)
	twin.Author = bot
	twin.CreatedAt = devPR.CreatedAt.Add(2 * time.Minute) // opened in the same run
	other := merged(41, "dev", "deps/npm/dev/other-1", "bump other", "d41", 30)
	other.Author = bot
	notTwin := stagePR(402, "deps/npm/stage/other-1", "bump other", "", 20) // a person's branch of the same name
	notTwin.CreatedAt = other.CreatedAt
	tierFirst := merged(42, "dev", "dev/x", "x", "d42", 30)
	stageFirst := stagePR(403, "stage/x", "x", "", 20)
	stageFirst.Author = tierFirst.Author
	stageFirst.CreatedAt = tierFirst.CreatedAt
	set := ghapi.PromoteSet{StageMerged: []*model.PR{twin, notTwin, stageFirst}, FirstMerged: []*model.PR{devPR, other, tierFirst}}
	in := contentIn(set, nil, nil, "", nil)
	in.Go = map[int]bool{401: true}
	changes, _ := Locate(in)
	by := map[int]*Change{}
	for _, c := range changes {
		by[c.Number()] = c
	}
	if c := by[40]; c == nil || c.Promo != twin || c.Where != OnStage || c.Tag != "go" {
		t.Errorf("#40: %+v, want carried by its twin #401, go", c)
	}
	if c := by[41]; c == nil || c.Promo != nil {
		t.Errorf("#41: %+v, want on the first tier (#402 has another author)", c)
	}
	if c := by[42]; c == nil || c.Promo != nil {
		t.Errorf("#42: %+v, want on the first tier (the tier as first segment is no twin)", c)
	}
}

func TestTwinHeads(t *testing.T) {
	for _, tc := range []struct {
		head string
		want []string
	}{
		{"deps/npm/dev/lib-2", []string{"deps/npm/stage/lib-2"}},
		{"dev/x", nil},
		{"a/dev", nil},
		{"a/dev/b/dev/c", []string{"a/stage/b/dev/c", "a/dev/b/stage/c"}},
		{"feat/develop/x", nil},
	} {
		got := twinHeads(tc.head, "dev", "stage")
		if len(got) != len(tc.want) {
			t.Errorf("%q: %v, want %v", tc.head, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%q: %v, want %v", tc.head, got, tc.want)
			}
		}
	}
}

// A bot reuses a branch name across updates: the twin is the staging PR
// opened in the same run (within twinWindow), never an older update's,
// and never one that takes a change from a staging PR that names it.
func TestLocateBotTwinReusedBranch(t *testing.T) {
	bot := model.Actor{Login: "app/updater"}
	oldDev := merged(39, "dev", "deps/npm/dev/lib-2", "bump lib to 2.1", "d39", 200*time.Hour)
	oldDev.Author, oldDev.CreatedAt = bot, now.Add(-201*time.Hour)
	oldTwin := stagePR(399, "deps/npm/stage/lib-2", "bump lib to 2.1", "", 199)
	oldTwin.Author, oldTwin.CreatedAt = bot, oldDev.CreatedAt
	newDev := merged(40, "dev", "deps/npm/dev/lib-2", "bump lib to 2.2", "d40", 30*time.Hour)
	newDev.Author, newDev.CreatedAt = bot, now.Add(-31*time.Hour)
	named := merged(41, "dev", "deps/npm/dev/lib-3", "bump lib to 3", "d41", 30)
	named.Author = bot
	namedTwin := stagePR(411, "deps/npm/stage/lib-3", "bump lib to 3", "", 25)
	namedTwin.Author, namedTwin.CreatedAt = bot, named.CreatedAt
	promo := stagePR(500, "promote/41-stage", "Promote #41 to stage", "", 10)
	set := ghapi.PromoteSet{StageMerged: []*model.PR{oldTwin, namedTwin, promo}, FirstMerged: []*model.PR{oldDev, newDev, named}}
	changes, _ := Locate(contentIn(set, nil, nil, "", nil))
	by := map[int]*Change{}
	for _, c := range changes {
		by[c.Number()] = c
	}
	if c := by[40]; c == nil || c.Promo != nil {
		t.Errorf("#40: %+v, want on the first tier (#399 is an older update's twin)", c)
	}
	if c := by[41]; c == nil || c.Promo != promo {
		t.Errorf("#41: %+v, want carried by #500, which names it", c)
	}
}

// An open staging PR whose body names a change still carries it: staging
// can't hold its files before it merges.
func TestLocateBodyMentionOpenStands(t *testing.T) {
	open := stagePR(310, "alice/stage-x", "Stage: misc", "carries #20", 0)
	open.MergedAt = nil
	set := ghapi.PromoteSet{StageOpen: []*model.PR{open}, FirstMerged: []*model.PR{merged(20, "dev", "feat/a", "a", "d20", 30)}}
	blobs := map[string]string{"d20^1:w.yml": "W0", "d20:w.yml": "W1", "S:w.yml": "W0"}
	changes, _ := Locate(contentIn(set, map[int][]string{20: {"w.yml"}}, blobs, "", nil))
	if len(changes) != 1 || changes[0].Number() != 20 || changes[0].Promo != open || changes[0].Where != Promoting {
		t.Errorf("changes %+v, want #20 promoting in #310", changes)
	}
}

// A path that names nothing after the change proves nothing unless it
// named something before (the change deleted it): GitHub answers alike
// for a path it cannot read (a submodule, a commit it doesn't have). A
// change with no net diff (a back-merge of what the tier holds) has
// nothing to promote.
func TestLocateContentNullsAndEmpty(t *testing.T) {
	set := ghapi.PromoteSet{FirstMerged: []*model.PR{
		merged(50, "dev", "deps/sub", "bump a submodule", "d50", 30),
		merged(51, "chore", "sync/back", "sync from staging", "d51", 29),
	}}
	paths := map[int][]string{50: {"vendor/sub"}, 51: {}}
	blobs := map[string]string{"d50:vendor/sub": "", "d50^1:vendor/sub": "", "S:vendor/sub": "", "P:vendor/sub": ""}
	l := LocateAll(contentIn(set, paths, blobs, "T", nil))
	got := where(l.Changes)
	if w, listed := got[50]; !listed || w != OnFirst {
		t.Errorf("#50 where %v (listed %v), want listed on the first tier", w, listed)
	}
	if _, listed := got[51]; listed {
		t.Errorf("#51 listed; it changes nothing")
	}
}
