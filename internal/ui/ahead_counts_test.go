package ui

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// fullCompareRefused is a fake whose full compare (250 commits and the
// files) is refused: the ahead count must not need it.
type fullCompareRefused struct{ *fake.Client }

func (fullCompareRefused) Compare(context.Context, model.Repo, string, string) (ghapi.CompareResult, error) {
	return ghapi.CompareResult{}, errors.New("the ahead count asked for the full compare")
}

// TestAheadReadsCountsOnly: a stale approval's ahead count comes from
// the counts-only compare.
func TestAheadReadsCountsOnly(t *testing.T) {
	const approved, head = "1111111111111111111111111111111111111111", "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	pr := &model.PR{Repo: model.Repo{Owner: "acme", Name: "infra"}, Number: 7, State: "OPEN", HeadRefOid: head, ReviewDecision: "APPROVED"}
	pr.Opinions.Nodes = []model.Review{{Author: model.Actor{Login: "alice"}, State: "APPROVED",
		SubmittedAt: time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC), Commit: &model.ReviewCommit{Oid: approved}}}
	f := fake.New("alice")
	f.Compares = map[string]ghapi.CompareResult{approved + "..." + head: {AheadBy: 3}}
	var a aheadCache
	prs := []*model.PR{pr}
	keys := a.read(context.Background(), fullCompareRefused{f}, prs, "alice")
	a.apply(prs, keys)
	if keys[0] == "" || pr.ApprovalAhead != 3 {
		t.Errorf("ahead %d (key %q)", pr.ApprovalAhead, keys[0])
	}
}
