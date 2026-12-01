package ghapi

import (
	"context"
	"io"
	"net/http"
	"testing"
)

// TestDeploymentsAndStatuses: the newest deployment to an environment and
// its newest status, one of each per call.
func TestDeploymentsAndStatuses(t *testing.T) {
	s := newServer(t)
	app := infra
	s.handle("GET", "/repos/acme/infra/deployments", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("environment") != "review apps" || q.Get("per_page") != "1" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[{"id":12,"ref":"v2.4.0","sha":"9b1e4a7cc","environment":"review apps","task":"deploy","description":"","creator":{"login":"bob"},"created_at":"2026-11-17T15:00:00Z","updated_at":"2026-11-17T15:05:00Z"}]`)
	})
	s.handle("GET", "/repos/acme/infra/deployments/12/statuses", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "1" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `[{"id":99,"state":"waiting","description":"waiting for store review","log_url":"https://ci.example.com/12","environment_url":"","creator":{"login":"infra-bot"},"created_at":"2026-11-17T15:06:00Z"}]`)
	})
	cl := s.client(t)
	ctx := context.Background()
	deps, err := cl.Deployments(ctx, app, "review apps")
	if err != nil || len(deps) != 1 || deps[0].ID != 12 || deps[0].Ref != "v2.4.0" || deps[0].Creator.Login != "bob" || deps[0].UpdatedAt.Minute() != 5 {
		t.Fatalf("deployments: %+v %v", deps, err)
	}
	sts, err := cl.DeploymentStatuses(ctx, app, 12)
	if err != nil || len(sts) != 1 || sts[0].State != "waiting" || sts[0].LogURL != "https://ci.example.com/12" || sts[0].CreatedAt.Minute() != 6 {
		t.Fatalf("statuses: %+v %v", sts, err)
	}
	if n := s.count(); n != 2 {
		t.Errorf("requests = %d, want 2", n)
	}
}
