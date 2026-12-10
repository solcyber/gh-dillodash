package promote

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// The refresh reads the content proof's paths and blobs once (kept for
// good: a merged PR's paths and a blob at a full commit never change),
// takes staging's and production's tips from the compare it already
// reads, and reads the first tier's tip only when a proof needs it,
// once a refresh. When staging moves, only the blobs at its new tip are
// read.
func TestRefreshContentProofReads(t *testing.T) {
	w, app := newWF(t)
	app.Fake.Promote = map[model.Repo]ghapi.PromoteSet{web: {FirstMerged: []*model.PR{
		merged(12, "dev", "feat/a", "a", "d12", 30), // staging holds it as it left it
		merged(13, "dev", "feat/b", "b", "d13", 29), // staging holds it as the tip has it
		merged(14, "dev", "feat/c", "c", "d14", 28), // not on staging
	}}}
	app.Fake.Compares = map[string]ghapi.CompareResult{"main...stage": {MergeBaseSHA: "S", BaseSHA: "P"}}
	app.Fake.Paths = map[string]ghapi.ChangedPaths{
		"acme/web#12": {Head: "h12", Base: "dev", Total: 1, Paths: []string{"a.txt"}},
		"acme/web#13": {Head: "h13", Base: "dev", Total: 1, Paths: []string{"b.txt"}},
		"acme/web#14": {Head: "h14", Base: "dev", Total: 1, Paths: []string{"c.txt"}},
	}
	app.Fake.BlobSHAs = map[string]string{
		"d12:a.txt": "A1", "S:a.txt": "A1", "S2:a.txt": "A1", "P:a.txt": "A0",
		"d13:b.txt": "B1", "S:b.txt": "B2", "S2:b.txt": "B2", "T:b.txt": "B2", "P:b.txt": "B0",
		"d14:c.txt": "C1", "S:c.txt": "C0", "S2:c.txt": "C0", "T:c.txt": "C1",
	}
	app.Fake.Heads = map[string]string{"acme/web@dev": "T"}
	app.Fake.Ancestors = map[string]bool{"d13..T": true, "d14..T": true}
	reads := func() map[string]int {
		return map[string]int{"paths": app.Fake.Reads["changed_paths"], "blobs": app.Fake.Reads["blob_oids"], "tip": app.Fake.Reads["branch_head"]}
	}
	delta := func(before map[string]int) map[string]int {
		after := reads()
		out := map[string]int{}
		for k, v := range after {
			out[k] = v - before[k]
		}
		return out
	}
	check := func(what string, got map[string]int, paths, blobs, tip bool) {
		t.Helper()
		if (got["paths"] > 0) != paths || (got["blobs"] > 0) != blobs || (got["tip"] > 0) != tip || got["tip"] > 1 {
			t.Errorf("%s: reads %v, want paths %v blobs %v tip %v (at most one)", what, got, paths, blobs, tip)
		}
	}
	listed := func() []int { return numbers(state(app).Changes()) }

	before := reads()
	refresh(t, w, app)
	check("first refresh", delta(before), true, true, true)
	if got := listed(); len(got) != 1 || got[0] != 14 {
		t.Fatalf("listed %v, want only #14", got)
	}
	if rs := state(app).Repos[0]; rs.Carried != 2 {
		t.Errorf("carried %d, want 2", rs.Carried)
	}

	before = reads()
	refresh(t, w, app)
	check("steady refresh", delta(before), false, false, true)
	if got := listed(); len(got) != 1 || got[0] != 14 {
		t.Errorf("steady: listed %v, want only #14", got)
	}

	app.Fake.Compares = map[string]ghapi.CompareResult{"main...stage": {MergeBaseSHA: "S2", BaseSHA: "P"}}
	before = reads()
	refresh(t, w, app)
	check("staging moved", delta(before), false, true, true)
	if got := listed(); len(got) != 1 || got[0] != 14 {
		t.Errorf("moved: listed %v, want only #14", got)
	}
}
