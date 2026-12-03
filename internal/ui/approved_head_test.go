package ui

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestLocalApprovedNeedsBothHeads: an approval this session counts only
// for the head it was given at; an approval recorded with no head, or a
// row whose head isn't loaded, stands for no head at all.
func TestLocalApprovedNeedsBothHeads(t *testing.T) {
	m := &Model{approvedByMe: map[model.Ident]string{}}
	pr := &model.PR{Repo: model.Repo{Owner: "acme", Name: "infra"}, Number: 7, HeadRefOid: "abc"}
	m.approvedByMe[pr.Ident()] = "abc"
	if !m.localApproved(pr) {
		t.Error("same head: approved")
	}
	m.approvedByMe[pr.Ident()] = ""
	if m.localApproved(pr) {
		t.Error("recorded with no head: not approved")
	}
	m.approvedByMe[pr.Ident()] = "abc"
	if m.localApproved(&model.PR{Repo: pr.Repo, Number: 7}) {
		t.Error("a row with no head: not approved")
	}
}
