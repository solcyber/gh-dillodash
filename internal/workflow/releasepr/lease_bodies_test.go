package releasepr

import (
	"context"
	"errors"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// commentsRefused is a fake whose full labelled read (bodies and a
// hundred comments each) is refused: a lease read must not need it.
type commentsRefused struct{ *fake.Client }

func (commentsRefused) IssuesWithLabel(context.Context, model.Repo, string, int) ([]*model.Issue, error) {
	return nil, errors.New("the lease read asked for the issues' comments")
}

// TestLeasesReadBodiesOnly: the release leases come from the lease
// issues' bodies, read without their comments.
func TestLeasesReadBodiesOnly(t *testing.T) {
	w, app := newWF(t, false)
	w.cfg.LeaseLabel = "release-lease"
	w.leaseRepo = infra
	app.Fake.Labelled = map[model.Repo]map[string][]*model.Issue{infra: {"release-lease": {{Repo: infra, Number: 31, State: "OPEN", Body: leaseBody}}}}
	leases, _, err := w.leases(context.Background(), commentsRefused{app.Fake}, utc(4, 0))
	if err != nil {
		t.Fatal(err)
	}
	if l := leases["acme/web-portal"]; l == nil || l.Holder != "late" || l.Issue != 31 {
		t.Errorf("leases %+v", leases)
	}
}
