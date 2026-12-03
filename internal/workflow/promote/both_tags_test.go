package promote

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestBothTagsReadHeld: a unit carrying go and hold (a flip that stopped
// after its first write) reads held, as the release cut reads it, and a
// go unit behind it waits on it.
func TestBothTagsReadHeld(t *testing.T) {
	set := ghapi.PromoteSet{
		StageMerged: []*model.PR{
			merged(301, "stage", "unit-a", "a unit", "s301", 30),
			merged(302, "stage", "unit-b", "another unit", "s302", 20),
		},
	}
	_, ahead, _ := StageOrder(compare(301, 302))
	in := Inputs{Repo: web, First: "dev", Stage: "stage", Prod: "main", Set: set,
		Units: []int{301, 302}, Ahead: ahead, AheadOK: true,
		Go: map[int]bool{301: true, 302: true}, Hold: map[int]bool{301: true},
	}
	changes, _ := Locate(in)
	by := map[int]*Change{}
	for _, c := range changes {
		by[c.Number()] = c
	}
	if c := by[301]; c == nil || c.Tag != "hold" {
		t.Errorf("#301 carries both: %+v", c)
	}
	if c := by[302]; c == nil || c.Tag != "go" || c.BlockedBy != 301 {
		t.Errorf("#302 waits on the held #301: %+v", c)
	}
}
