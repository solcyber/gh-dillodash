package maintenancewindow

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// FuzzParseMarker: ParseMarker never panics on any comment body.
func FuzzParseMarker(f *testing.F) {
	for _, s := range []string{
		"",
		markerComment("2026-10-21", true, "2026-10-21T16:31:00Z", bot).Body,
		"<!-- window-queue {} -->",
		`<!-- window-queue {"plan_id": 7, "night": ["x"], "revertible": "yes", "stacks": [1, null]} -->`,
		"<!-- window-queue {\"night\": \"2026-10-21\" -->",
		"<!-- window-queue {\"a\": {\"b\": {\"c\": [[[]]]}}} --> <!-- window-queue {} -->",
	} {
		f.Add(bot, s)
		f.Add("alice", s)
	}
	cfg := testCfg().MaintenanceWindow
	f.Fuzz(func(t *testing.T, login, body string) {
		ParseMarker([]model.Comment{{Author: model.Actor{Login: login}, Body: body}}, cfg)
	})
}

// FuzzParseManifests: ParseManifests never panics on any manifest issue.
func FuzzParseManifests(f *testing.F) {
	full := manifestFor(5, "2026-10-21", "scheduled", []map[string]any{
		{"pr": 12, "repo": "acme/infra", "flag": "scheduled", "start_utc": "2026-10-22T03:00:00Z"},
	}, []string{"alice", "bob"})
	for _, c := range []struct{ title, body string }{
		{full.Title, full.Body},
		{"Window 2026-10-21 23:00 ET", "x"},
		{"Window 2026-10-21 23:00 ET", "<!-- window-manifest:begin\n{}\nwindow-manifest:end -->"},
		{"", `<!-- window-manifest:begin {"night": 3, "items": [1, "x", {"pr": "y", "lane_order": -1}], "attendees": "bob"} window-manifest:end -->`},
		{"Window 2026-02-30 23:00 ET", `<!-- window-manifest:begin {"items": [{"final": "no"}]} window-manifest:end -->`},
	} {
		f.Add(c.title, c.body, 5)
	}
	cfg := testCfg().MaintenanceWindow
	f.Fuzz(func(t *testing.T, title, body string, number int) {
		issues := []*model.Issue{
			{Repo: infra, Number: number, Title: title, Body: body},
			{Repo: infra, Number: number + 1, Title: title, Body: body},
		}
		ParseManifests(issues, cfg)
	})
}
