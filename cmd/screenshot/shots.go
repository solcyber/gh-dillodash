package main

import (
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ui"
)

// A shot is one picture of the gallery: a key script on the demo fixture,
// drawn at a size, in a glyph set, with or without motion. The docs embed
// them from docs/shots/<name>.png with ui.ShotCaptions as the alt text;
// shots_test.go keeps the three in step.
type shot struct {
	Name       string
	Cols, Rows int    // 0: 128×24
	Icons      string // "" = nerd | unicode | ascii
	Steps      []string
	Expect     []string // text the frame must show: the script landed where it meant to
	Opts       ui.SnapshotOptions
	Night      bool   // on the release-night fixture (--demo-night) instead of the demo's
	Agent      bool   // on the agent fixture (--demo-agent)
	Tier       string // "" = truecolor | "256" | "16" | "mono": the color depth it is drawn at
	Subdued    bool   // painted in subdued mode's grays (Steps press z for its screen)
}

// The fixture's list, top to bottom: "your turn" first (the cursor
// starts on its head): infra 7101 and 7103 (deploys on you), the release
// web-portal#91, the reviews infra#41 and infra#46 and the stale release environment;
// then every row in its own section: infra#44 (draft),
// web-portal#92, infra#41 (plan digests), infra#42, infra#46 (one plan), the waiting runs
// web-portal 7102 (waits on the dba team), infra 7101 and infra 7103, the
// releases web-portal#91 and #90 (in flight), the stage line, the
// promote changes, the followed environments beta and release, the window night with its manifest infra#20 and the
// queued infra#43, the no review needed infra#45, then the issues web-portal#19, infra#17,
// infra#18. Expect pins each script to what it means to show, so a new
// row in the fixture fails the test instead of the picture.
var shots = []shot{
	{Name: "list", Expect: []string{"your turn", "approve prod"}},
	{Name: "list-narrow", Cols: 80},
	{Name: "narrow-50x12", Cols: 50, Rows: 12},
	{Name: "pr-detail", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "enter"}, Expect: []string{"web-portal#92", "description"}},
	{Name: "pr-files", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "enter", "f"}},
	{Name: "pr-diff", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "enter", "f", "enter"}},
	{Name: "issue-detail", Steps: []string{"G", "enter"}, Expect: []string{"infra#18"}},
	{Name: "help", Steps: []string{"?"}},
	{Name: "subdued", Steps: []string{"z"}, Subdued: true, Expect: []string{"subdued: still, gray"}},
	{Name: "filter", Steps: []string{"/", "infra"}},
	{Name: "goto", Steps: []string{":", "91"}},
	{Name: "terraform-approve", Steps: []string{"j", "j", "j", "enter"}, Expect: []string{"infra#41", "plans"}},
	{Name: "terraform-approve-menu", Steps: []string{"j", "j", "j", "enter", "A"}, Expect: []string{"for which plan"}},
	{Name: "approve-menu", Steps: []string{"j", "j", "enter", "A"}, Expect: []string{"web-portal#91", "release NOW"}},
	{Name: "release-now-prompt", Steps: []string{"j", "j", "enter", "A", "2", "the referral fix is holding up signups"}, Expect: []string{"web-portal#91", "/release-now"}},
	{Name: "release-rail", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j"}, Expect: []string{"deploying 2/3"}},
	{Name: "release-card", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "enter"}, Expect: []string{"web-portal#90", "T+"}},
	{Name: "release-launch", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j"},
		Opts: ui.SnapshotOptions{Motion: true, Clock: 100, Fx: []ui.FxStart{{Name: "launch", Secs: fx.LaunchSecs, Elapsed: 3.1}}}},
	{Name: "release-launch-burst", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j"},
		Opts: ui.SnapshotOptions{Motion: true, Clock: 100, Fx: []ui.FxStart{{Name: "launch", Secs: fx.LaunchSecs, Elapsed: 2.05}}}},
	{Name: "waiting-runs", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j"}, Expect: []string{"deploys waiting", "approve: prod"}},
	{Name: "promote", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j"}, Expect: []string{"promote", "stage · go", "→ stage #912 · ready"}},
	{Name: "promote-tag", Steps: []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "P"}, Expect: []string{"#907 on stage", "go/907", "P only flips it"}},
	{Name: "deployments", Steps: []string{"G", "k", "k", "k", "k", "k", "k", "k"}, Expect: []string{"deployments", "stale · 3d", "waiting for store review"}},
	{Name: "failed-runs", Steps: []string{"G", "k", "k", "k", "k", "k", "k"}, Expect: []string{"failed runs", "land/docs-typo", "failure", "open the failed run"}},
	{Name: "waiting-runs-approve", Steps: []string{"D"}, Expect: []string{"approve 1 deployment of infra deploy #412"}},
	{Name: "no-review", Steps: []string{"G", "k", "k", "k"}, Expect: []string{"no review needed", "infra#45", "auto-merge armed"}},
	{Name: "set-approve", Steps: []string{"j", "j", "j", "enter", "q", "m", "j", "enter", "q", "m", "j", "j", "j", "j", "enter", "q", "m", "A"}, Rows: 30,
		Expect: []string{"approve these 2 as alice?", "/approve", "left out: infra#41"}},
	{Name: "window-card", Steps: []string{"G", "k", "k", "k", "k", "enter"}, Expect: []string{"infra#43", "staging/15-canary"}},
	{Name: "fortress", Steps: []string{"d"}, Expect: []string{"Manhattan"}},
	{Name: "fortress-chicago", Steps: []string{"d"}, Opts: ui.SnapshotOptions{City: "chicago"}, Expect: []string{"Chicago"}},
	{Name: "fortress-kowloon", Steps: []string{"d"}, Opts: ui.SnapshotOptions{City: "kowloon"}, Expect: []string{"Kowloon Walled City"}},
	{Name: "splash", Opts: ui.SnapshotOptions{Motion: true, Clock: 100, Advance: 0.9, KeepSplash: true}},
	{Name: "amos", Steps: []string{"/", "nothing-here"}, Opts: ui.SnapshotOptions{Motion: true, Clock: 100, Advance: 2.0}},
	// a manual release night (--demo-night), each shot one step further:
	// the first refresh after the splash brings the manifest in (r), the
	// bumped release is the last row (G); one A releases the set, then
	// the lane runs it while you watch
	{Name: "night-1-bumped", Night: true, Steps: nightSteps(1), Expect: []string{"#212", "bumped — A: release NOW", "scheduled 22:09"}},
	{Name: "night-2-set", Night: true, Steps: nightSteps(2), Expect: []string{"the whole release can go together", "release the whole set NOW (2)"}},
	{Name: "night-3-confirm", Night: true, Steps: nightSteps(3), Expect: []string{"post that on 2 releases as alice, in lane order", "2. db-migrations#64"}},
	{Name: "night-4-lane", Night: true, Steps: nightSteps(4), Expect: []string{"queued in lane", "posted 1 cancel(s) on the manifest"}},
	{Name: "night-5-prod", Night: true, Steps: nightSteps(5), Expect: []string{"deploy waiting · D", "released", "approve prod"}},
	{Name: "night-6-done", Night: true, Steps: nightSteps(6), Expect: []string{"approved 1 deployment of db-migrations#64 (prod)"}},
	// the room: the window is open, so the dashboard is the view out of
	// it; w steps out of the room to the plain dashboard
	{Name: "room", Night: true, Cols: 160, Rows: 48, Steps: nightSteps(1), Expect: []string{"back to work", "#212"},
		Opts: ui.SnapshotOptions{Motion: true, Clock: 100, Advance: 1.3}},
	{Name: "room-off", Night: true, Cols: 160, Rows: 48, Steps: append(nightSteps(1), "w"), Expect: []string{"#212", "steps back into the room"}},
	// the agent fixture: ops#12, then the agent's section (ops#8 plan-set,
	// ops#9 ceremony, legacy-tf#197, ops#2), then ops#14, ops#6, legacy-tf#5
	{Name: "agent-list", Agent: true, Steps: []string{"j"}, Expect: []string{"with Ada", "ops#8", "awaiting review"}},
	{Name: "agent-plan-set", Agent: true, Steps: []string{"j", "enter"}, Expect: []string{"plan-set (2 stacks)", "apply on approval", "A  /approve plan-set"}},
	{Name: "agent-approve", Agent: true, Steps: []string{"j", "enter", "A"}, Expect: []string{"/approve", "Post that on ops#8 as dana?"}},
	{Name: "agent-handoff", Agent: true, Steps: []string{"G", "k", "k", "enter", "H"}, Expect: []string{"hand ops#14 to Ada"}},
	{Name: "agent-merge-applies", Agent: true, Steps: []string{"j", "j", "j", "j", "j", "j", "enter", "M"}, Expect: []string{"MERGING APPLIES", "legacy-tf#197"}},
	{Name: "icons-nerd", Icons: "nerd"},
	{Name: "icons-unicode", Icons: "unicode"},
	{Name: "icons-ascii", Icons: "ascii"},
	// the color depths below truecolor
	{Name: "tier-16-night", Night: true, Steps: nightSteps(4), Tier: "16"},
	{Name: "tier-mono-list", Tier: "mono"},
}

// heroScripts are the README's picture: the list with the cursor where
// it starts, on the head of "your turn", then (the keys continue from there) the release
// web-portal#91's detail. heroExpect is what the second frame must show.
var (
	heroScripts = [][]string{
		{},
		{"j", "j", "enter"},
	}
	heroExpect = "web-portal#91"
)

func (s shot) size() (int, int) {
	c, r := s.Cols, s.Rows
	if c == 0 {
		c = 128
	}
	if r == 0 {
		r = 24
	}
	return c, r
}

func (s shot) glyphSet() string {
	if s.Icons == "" {
		return "nerd"
	}
	return s.Icons
}

// nightSteps are the keys of the release night up to step n of six: no
// key outside dillodash, nothing typed but the one reason.
func nightSteps(n int) []string {
	steps := [][]string{
		{"G"}, // the bumped release, approved: tonight's slots show from the first refresh
		{"A"}, // the whole set leads: both releases are ready and approved
		{"enter", "bumped from the window for time; both are ready", "enter"}, // one reason; the confirm lists the set
		{"y", "y"},      // posted on both in lane order; the migration's slot canceled in the same flow
		{"r", "r", "r"}, // watch: the portal releases, the lane runs the migration, which waits on prod
		{"n", "D", "y"}, // prod approved: both released
	}
	var out []string
	for _, s := range steps[:n] {
		out = append(out, s...)
	}
	return out
}
