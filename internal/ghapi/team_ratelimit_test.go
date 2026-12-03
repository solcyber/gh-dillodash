package ghapi

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"
)

// TestTeamMemberRateLimitIsAnError: a 403 that is a rate limit is an
// error, not "this token can't read the team" — the guard would
// otherwise remember a passing limit as the token's reach for the rest
// of the session. A plain 403 still reads as unreadable.
func TestTeamMemberRateLimitIsAnError(t *testing.T) {
	s := newServer(t)
	limited := true
	s.handle("GET", "/orgs/acme/teams/approvers", func(w http.ResponseWriter, r *http.Request) {
		if limited {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", itoa(time.Now().Add(10*time.Minute).Unix()))
		}
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"message":"forbidden"}`)
	})
	c := s.client(t)
	if _, err := c.TeamMember(context.Background(), "acme", "approvers", "alice"); err == nil || !IsRateLimit(err) {
		t.Errorf("a rate-limited 403 is a rate-limit error, got %v", err)
	}
	limited = false
	m, err := c.TeamMember(context.Background(), "acme", "approvers", "alice")
	if err != nil || m.Readable {
		t.Errorf("a plain 403 reads unreadable: %+v %v", m, err)
	}
}
