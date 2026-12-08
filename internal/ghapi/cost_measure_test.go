package ghapi

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// usageClient is s.client counting its requests in u.
func usageClient(t *testing.T, s *server, u *Usage) *GitHub {
	t.Helper()
	host, _, _ := net.SplitHostPort(strings.TrimPrefix(s.URL, "http://"))
	c, err := New(Options{Host: host, Token: "tok-alice", Version: "test", BaseURL: s.URL, Timeout: 2 * time.Second, Usage: u})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestCostETagChurn measures a session of 20 refreshes, each reading 10
// URLs that stand (their answers 304) and 40 that a refresh reads once
// (runs of heads that come and go): the billable answers (200s) and the
// free 304s. The stand-still URLs must stay free after the first read.
func TestCostETagChurn(t *testing.T) {
	s := newServer(t)
	s.handle("GET", "/stable", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"s"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"s"`)
		io.WriteString(w, `{}`)
	})
	s.handle("GET", "/oneoff", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"o"`)
		io.WriteString(w, `{}`)
	})
	u := NewUsage()
	c := usageClient(t, s, u)
	ctx := context.Background()
	n := 0
	for refresh := range 20 {
		for i := range 10 {
			if _, err := c.getCached(ctx, c.restURL("stable?u="+strconv.Itoa(i)), acceptJSON); err != nil {
				t.Fatal(err)
			}
		}
		for range 40 {
			n++
			if _, err := c.getCached(ctx, c.restURL("oneoff?n="+strconv.Itoa(n)), acceptJSON); err != nil {
				t.Fatal(err)
			}
		}
		_ = refresh
	}
	tot := u.Snapshot().Total()
	t.Logf("20 refreshes: %d billable 200s, %d free 304s", tot.REST, tot.REST304)
	if want := 10 + 20*40; tot.REST != want {
		t.Errorf("billable answers %d, want %d (the 10 standing URLs once each)", tot.REST, want)
	}
}

// TestCostRequestedOrgsRows measures 10 refreshes of requested_orgs
// searches that find 20 PRs of a repo the list reads in full and 3 of
// another: the GraphQL requests and the PR rows fetched.
func TestCostRequestedOrgsRows(t *testing.T) {
	hits := append(hitsIn("acme/infra", 1, 20), hitsIn("acme/web-portal", 101, 103)...)
	ss := newSearchServer(t, hits)
	ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeSearchJSON(hits)) }
	u := NewUsage()
	c := usageClient(t, ss.server, u)
	for range 10 {
		if out, err := c.ListRequestedOrgs(context.Background(), []string{"acme"}, []model.Repo{infra}); err != nil || len(out.PRs) != 3 {
			t.Fatalf("%v %d", err, len(out.PRs))
		}
	}
	rows := 0
	for _, r := range ss.requests() {
		switch {
		case r == "s0":
			rows += len(hits)
		case strings.HasPrefix(r, "h0:"):
			rows += len(strings.Fields(strings.TrimPrefix(r, "h0:")))
		}
	}
	tot := u.Snapshot().Total()
	t.Logf("10 refreshes: %d GraphQL requests, %d PR rows fetched", tot.GQL, rows)
	if rows > 10*len(hits)/2 {
		t.Errorf("%d rows fetched for 30 kept", rows)
	}
}
