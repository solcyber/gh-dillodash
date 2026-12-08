package maintenancewindow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

var (
	infra  = model.Repo{Owner: "acme", Name: "infra"}
	portal = model.Repo{Owner: "acme", Name: "web-portal"}
)

const (
	pid  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	pidB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	pidC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	bot  = "infra-bot"
)

// testCfg is the acme fixture: manifests on acme/infra, the conductor
// infra-bot, the default New York window labeled ET.
func testCfg() *config.Config {
	cfg := config.Default()
	cfg.Reviews.Repos = []model.Repo{infra}
	mw := wftest.Window()
	mw.TZLabel = "ET"
	mw.ManifestTitle = "Window {night} 23:00 ET"
	mw.ManifestRepo = infra
	mw.ConductorBot = bot
	cfg.MaintenanceWindow = mw
	ta := config.DefaultTerraformApprove()
	ta.DigestBot = bot
	cfg.TerraformApprove = ta
	return cfg
}

func at(iso string) time.Time {
	t, err := clock.ParseUTC(iso)
	if err != nil {
		panic(err)
	}
	return t
}

func check(t *testing.T, name string, cond bool) {
	t.Helper()
	if !cond {
		t.Errorf("FAIL - %s", name)
	}
}

func boolp(b bool) *bool { return &b }

func markerComment(night string, revertible bool, queuedAt, login string) model.Comment {
	m, _ := json.Marshal(map[string]any{"comment_id": 1, "plan_id": pid, "night": night, "revertible": revertible,
		"disruptive": true, "slow_types": []string{}, "queued_at": queuedAt})
	return model.Comment{Author: model.Actor{Login: login}, CreatedAt: at(queuedAt),
		Body: "**Queued for the maintenance window** …\n\n<!-- window-queue " + string(m) + " -->"}
}

func botC(body, iso string) model.Comment {
	return model.Comment{Author: model.Actor{Login: bot}, CreatedAt: at(iso), Body: body}
}

func human(login, body, iso string) model.Comment {
	return model.Comment{Author: model.Actor{Login: login}, CreatedAt: at(iso), Body: body}
}

var digestA = botC("### plan `staging/15-canary`\n\nPlan-id: `"+pid+"`", "2026-10-21T16:20:00Z")

func labelled(names ...string) model.Labels {
	var l model.Labels
	for _, n := range names {
		l.Nodes = append(l.Nodes, model.Label{Name: n})
	}
	return l
}

// qpr is a queued PR with a marker and a stack.
func qpr(number int, labels []string, marker map[string]any, stack string) *model.PR {
	pr := &model.PR{Repo: infra, Number: number, Title: fmt.Sprintf("PR %d", number), Labels: labelled(labels...)}
	info := &Info{Stack: stack}
	if marker != nil {
		raw, _ := json.Marshal(marker)
		info.Marker = ParseMarker([]model.Comment{{Author: model.Actor{Login: bot}, Body: "<!-- window-queue " + string(raw) + " -->"}}, testCfg().MaintenanceWindow)
	}
	pr.Set(Ext, info)
	return pr
}

func manifestIssue(number int, m map[string]any, title string, labels ...string) *model.Issue {
	body := "x"
	if m != nil {
		raw, _ := json.Marshal(m)
		body = "Maintenance window …\n\n<!-- window-manifest:begin\n" + string(raw) + "\nwindow-manifest:end -->\n"
	}
	return &model.Issue{Repo: infra, Number: number, Title: title, Body: body, Labels: labelled(labels...),
		Author: model.Actor{Login: bot}}
}

func manifestFor(number int, night, phase string, items []map[string]any, attendees []string, comments ...model.Comment) *model.Issue {
	m := map[string]any{"night": night, "phase": phase, "items": items, "notes": []string{}}
	if attendees != nil {
		m["attendees"] = attendees
	}
	i := manifestIssue(number, m, "Window "+night+" 23:00 ET", "window-manifest")
	i.Comments.Nodes = comments
	return i
}

func rowShape(rows []workflow.Row) []string {
	var out []string
	for _, r := range rows {
		switch v := r.Item.(type) {
		case string:
			out = append(out, "header:"+strings.TrimSpace(v))
		case *model.PR:
			out = append(out, fmt.Sprintf("%s:%d", r.Kind, v.Number))
		case *model.Issue:
			out = append(out, fmt.Sprintf("%s:%d", r.Kind, v.Number))
		}
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func segsText(segs []text.Seg) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

// ---- night maths ----

func TestNightMaths(t *testing.T) {
	cfg := testCfg().MaintenanceWindow
	nq := func(iso string) string { return NextQueueNight(at(iso), cfg) }
	check(t, "10:00 EDT queues for tonight", nq("2026-10-21T14:00:00Z") == "2026-10-21")
	check(t, "20:59 EDT still tonight", nq("2026-10-22T00:59:00Z") == "2026-10-21")
	check(t, "21:00 EDT (cutoff) -> tomorrow", nq("2026-10-22T01:00:00Z") == "2026-10-22")
	check(t, "00:30 EDT next day -> that day", nq("2026-10-22T04:30:00Z") == "2026-10-22")
	check(t, "20:59 EST (first EST night)", nq("2026-11-02T01:59:00Z") == "2026-11-01")
	check(t, "21:00 EST -> next day", nq("2026-11-02T02:00:00Z") == "2026-11-02")

	w2u := func(night string, hm clock.HM) time.Time {
		t, err := WallToUTC(night, hm, cfg)
		if err != nil {
			panic(err)
		}
		return t
	}
	check(t, "cutoff EDT 10-21 = 01:00Z", w2u("2026-10-21", clock.HM{H: 21}).Equal(at("2026-10-22T01:00:00Z")))
	check(t, "start EST 11-02 = 04:00Z", w2u("2026-11-02", clock.HM{H: 23}).Equal(at("2026-11-03T04:00:00Z")))
	check(t, "start EDT 2027-03-14 = 03:00Z", w2u("2027-03-14", clock.HM{H: 23}).Equal(at("2027-03-15T03:00:00Z")))
	_, err := WallToUTC("not-a-date", clock.HM{H: 23}, cfg)
	check(t, "a malformed night is an error", err != nil)

	check(t, "after the cutoff a plain approve queues for tomorrow night",
		QueueNightPhrase(at("2026-10-23T01:30:00Z"), cfg) == "tomorrow night's" && QueueNightPhrase(at("2026-10-22T22:00:00Z"), cfg) == "tonight's")
	check(t, "in the release window: 23:05 yes, 15:00 no, 22:59 yes, 23:30 no",
		InReleaseWindow(at("2026-10-22T03:05:00Z"), cfg) && !InReleaseWindow(at("2026-10-21T19:00:00Z"), cfg) &&
			InReleaseWindow(at("2026-10-22T02:59:00Z"), cfg) && !InReleaseWindow(at("2026-10-22T03:30:00Z"), cfg))
	check(t, "countdown to the start", Countdown("2026-10-21", at("2026-10-22T00:57:00Z"), cfg) == "starts in 2h03m" &&
		Countdown("2026-10-21", at("2026-10-22T03:00:00Z"), cfg) == "" &&
		Countdown("2026-10-21", at("2026-10-22T02:56:00Z"), cfg) == "starts in 4m")
	check(t, "night labels", NightLabel("2026-10-21", at("2026-10-21T22:00:00Z"), cfg) == "window 2026-10-21 23:00 ET, tonight" &&
		NightLabel("2026-10-22", at("2026-10-21T22:00:00Z"), cfg) == "window 2026-10-22 23:00 ET, tomorrow night" &&
		NightLabel("2026-10-24", at("2026-10-21T22:00:00Z"), cfg) == "window 2026-10-24 23:00 ET, Sat")

	other := wftest.Window()
	other.Timezone, other.Start, other.Cutoff = "Europe/London", clock.HM{H: 22}, clock.HM{H: 20}
	other.TZLabel = "UK"
	check(t, "another zone and start follow the config", NextQueueNight(at("2026-10-21T19:30:00Z"), other) == "2026-10-22" &&
		NightLabel("2026-10-21", at("2026-10-21T12:00:00Z"), other) == "window 2026-10-21 22:00 UK, tonight")
}

// ---- markers and manifests ----

func TestMarkersAndManifests(t *testing.T) {
	cfg := testCfg().MaintenanceWindow
	mk := ParseMarker([]model.Comment{markerComment("2026-10-20", true, "2026-10-21T16:31:00Z", bot),
		markerComment("2026-10-21", true, "2026-10-21T16:31:00Z", bot)}, cfg)
	check(t, "latest bot marker wins", mk != nil && mk.Night == "2026-10-21" && mk.PlanID == pid && mk.Revertible != nil && *mk.Revertible)
	check(t, "a marker from a human is ignored", ParseMarker([]model.Comment{markerComment("2026-10-21", true, "2026-10-21T16:31:00Z", "mallory")}, cfg) == nil)
	check(t, "a login that only starts with the bot's is a human", ParseMarker([]model.Comment{markerComment("2026-10-21", true, "2026-10-21T16:31:00Z", bot+"-er")}, cfg) == nil)
	check(t, "the bot's App form is the bot", ParseMarker([]model.Comment{markerComment("2026-10-21", true, "2026-10-21T16:31:00Z", bot+"[bot]")}, cfg) != nil)
	check(t, "malformed marker ignored", ParseMarker([]model.Comment{{Author: model.Actor{Login: bot}, Body: "<!-- window-queue {not json} -->"}}, cfg) == nil)
	check(t, "non-dict marker JSON ignored", ParseMarker([]model.Comment{{Author: model.Actor{Login: bot}, Body: "<!-- window-queue [1, 2] -->"}}, cfg) == nil)
	check(t, "stack from the newest digest", LatestPlanStack([]model.Comment{digestA}, nil) == "staging/15-canary")
	nochg := botC("### plan `prod/12-other` — no changes\nPlan ran green.", "2026-10-21T16:25:00Z")
	check(t, "queued stack: the newest real digest, not a no-changes notice", LatestPlanStack([]model.Comment{digestA, nochg}, nil) == "staging/15-canary")
	check(t, "queued stack: the marker's own stacks first, joined like the conductor",
		LatestPlanStack([]model.Comment{nochg}, &Marker{Stacks: []string{"staging/10-b", "prod/10-a"}}) == "staging/10-b + prod/10-a")

	mans := ParseManifests([]*model.Issue{manifestFor(3545, "2026-10-21", "frozen", []map[string]any{{"pr": 3544}}, nil)}, cfg)
	check(t, "manifest parsed by night", len(mans) == 1 && mans["2026-10-21"] != nil && len(mans["2026-10-21"].Items) == 1 && mans["2026-10-21"].Items[0].PR == 3544)
	check(t, "issue without a block is ignored", len(ParseManifests([]*model.Issue{{Title: "Window 2026-10-21 23:00 ET", Body: "no block"}}, cfg)) == 0)
	noNight := manifestIssue(3546, map[string]any{"items": []any{}}, "Window 2026-10-23 23:00 ET")
	check(t, "a block without a night reads the title", ParseManifests([]*model.Issue{noNight}, cfg)["2026-10-23"] != nil)
	dup := ParseManifests([]*model.Issue{
		manifestIssue(3551, map[string]any{"night": "2026-10-22", "items": []any{}, "phase": "dup"}, "Window 2026-10-22 23:00 ET"),
		manifestIssue(3550, map[string]any{"night": "2026-10-22", "items": []any{}, "phase": "first"}, "Window 2026-10-22 23:00 ET")}, cfg)
	check(t, "duplicate manifests: lowest issue number wins", dup["2026-10-22"].Issue == 3550 && dup["2026-10-22"].Phase == "first")

	mi := func(number int, night string, labels ...string) *model.Issue {
		return &model.Issue{Repo: infra, Number: number, Title: "Window " + night + " 23:00 ET", Labels: labelled(labels...)}
	}
	check(t, "manifest night: label + title", ManifestIssueNight(mi(3891, "2026-10-26", "window-manifest", "do-not-groom", "groomed"), cfg) == "2026-10-26")
	check(t, "manifest night: the title alone is not enough", ManifestIssueNight(mi(1, "2026-10-26", "bug"), cfg) == "")
	odd := mi(2, "2026-10-26", "window-manifest")
	odd.Title = "Window tonight"
	check(t, "manifest night: the label alone is not enough", ManifestIssueNight(odd, cfg) == "")
	custom := testCfg().MaintenanceWindow
	custom.ManifestTitle, custom.ManifestLabel = "Nightly {night}", "nightly"
	check(t, "the manifest title and label follow the config",
		ManifestIssueNight(&model.Issue{Title: "Nightly 2026-10-26", Labels: labelled("nightly")}, custom) == "2026-10-26" &&
			ManifestIssueNight(mi(3, "2026-10-26", "window-manifest"), custom) == "")
}

// ---- grouping and status ----

func fixtureManifests() map[string]*Manifest {
	return map[string]*Manifest{
		"2026-10-21": {Night: "2026-10-21", Items: []Item{{PR: 3544, Flag: "scheduled", StartUTC: "2026-10-22T03:04:00Z", Status: "scheduled"}}},
		"2026-10-20": {Night: "2026-10-20", Items: []Item{{PR: 3500, Flag: "attended-only", Reasons: []string{"not revertible and no attendee"}, Status: "attended-only"}}},
	}
}

func TestPlacementAndRows(t *testing.T) {
	cfg := testCfg().MaintenanceWindow
	now := at("2026-10-21T22:00:00Z") // 18:00 EDT, before the cutoff
	scheduled := qpr(3544, []string{"window:queued", "window:scheduled"}, map[string]any{"night": "2026-10-21", "revertible": true, "queued_at": "2026-10-21T16:31:00Z"}, "staging/x")
	tomorrow := qpr(3600, []string{"window:queued"}, map[string]any{"night": "2026-10-22", "revertible": false, "queued_at": "2026-10-22T02:00:00Z"}, "staging/x")
	rolled := qpr(3500, []string{"window:queued", "window:rolled"}, map[string]any{"night": "2026-10-20", "revertible": true, "queued_at": "2026-10-20T15:00:00Z"}, "staging/x")
	plain := qpr(3543, []string{"window:queued"}, map[string]any{"night": "2026-10-21", "revertible": true, "queued_at": "2026-10-21T16:35:00Z"}, "staging/x")
	manifests := fixtureManifests()

	rows := QueueRows([]*model.PR{tomorrow, rolled, plain, scheduled}, nil, manifests, now, nil, nil, cfg)
	shape := rowShape(rows)
	check(t, "section header counts all four", shape[0] == "header:queued for the maintenance window (4)")
	var headers []string
	for _, r := range rows[1:] {
		if r.Kind == "header" {
			headers = append(headers, r.Item.(string))
		}
	}
	check(t, "tonight's sub-header comes first", len(headers) == 2 && strings.Contains(headers[0], "2026-10-21 23:00 ET, tonight"))
	check(t, "tomorrow's sub-header second", len(headers) == 2 && strings.Contains(headers[1], "2026-10-22 23:00 ET, tomorrow night"))
	check(t, "sub-headers carry their night", rows[1].Meta[workflow.NightRow] == "2026-10-21")
	var order []string
	for _, s := range shape {
		if strings.HasPrefix(s, "queued:") {
			order = append(order, s)
		}
	}
	check(t, "tonight: scheduled first, then by queue time; tomorrow last", eq(order, []string{"queued:3544", "queued:3500", "queued:3543", "queued:3600"}))
	check(t, "scheduled shows its ET slot", InfoOf(scheduled).Status == "scheduled 23:04 ET")
	check(t, "plain queued", InfoOf(plain).Status == "queued")
	check(t, "rolled shows the reason", InfoOf(rolled).Status == "rolled: not revertible and no attendee")
	check(t, "each PR knows its night", InfoOf(scheduled).Night == "2026-10-21" && InfoOf(tomorrow).Night == "2026-10-22")
	p, _ := Place(rolled, manifests, now, cfg)
	check(t, "a rolled item from a past night moves to the next night", p.Night == "2026-10-21")

	late := at("2026-10-22T01:30:00Z") // 21:30 EDT
	p, _ = Place(plain, manifests, late, cfg)
	check(t, "after the cutoff an unscheduled item shows tomorrow", p.Night == "2026-10-22")
	p, _ = Place(scheduled, manifests, late, cfg)
	check(t, "after the cutoff a scheduled item stays tonight", p.Night == "2026-10-21")
	p, _ = Place(qpr(1, []string{"window:queued"}, nil, ""), map[string]*Manifest{}, now, cfg)
	check(t, "no marker at all falls back to the next night", p.Night == "2026-10-21")

	// malformed window data degrades to a placeholder instead of a crash
	bad := qpr(5, []string{"window:queued", "window:scheduled"}, map[string]any{"night": "not-a-date"}, "")
	badMans := map[string]*Manifest{"2026-10-21": {Night: "2026-10-21", Items: []Item{{PR: 5, Flag: "scheduled", StartUTC: "soon"}}}}
	rows = QueueRows([]*model.PR{bad}, nil, badMans, now, nil, nil, cfg)
	check(t, "malformed window data degrades to queued (?)", InfoOf(bad).Status == "queued (?)" && rowShape(rows)[len(rows)-1] == "queued:5")
	_, err := Place(qpr(6, []string{"window:queued"}, map[string]any{"night": "not-a-date"}, ""), map[string]*Manifest{}, now, cfg)
	check(t, "a malformed marker night is an error", err != nil)

	// a held item reads awaiting /release with the ET deadline
	held := qpr(3544, []string{"window:queued", "window:scheduled"}, map[string]any{"night": "2026-10-21"}, "")
	heldMans := map[string]*Manifest{"2026-10-21": {Night: "2026-10-21", Items: []Item{{PR: 3544, Flag: "scheduled", Revertible: boolp(false),
		StartUTC: "2026-10-22T03:00:00Z", ReleaseByUTC: "2026-10-22T03:05:00Z", Status: "waiting for /release until 2026-10-22T03:05:00Z"}}}}
	p, _ = Place(held, heldMans, at("2026-10-22T03:01:00Z"), cfg)
	check(t, "a held item reads awaiting /release with the ET deadline", p.Status == "awaiting /release, 23:05 ET")
}

func TestQueuedPlanState(t *testing.T) {
	c := testCfg()
	cfg, ta := c.MaintenanceWindow, c.TerraformApprove
	queuedA := markerComment("2026-10-22", true, "2026-10-22T16:33:40Z", bot)
	digestB := botC("### plan `prod/09-web`\n\nPlan-id: `"+pidB+"`\nPlan: 2 to add, 0 to change, 0 to destroy.", "2026-10-22T23:19:44Z")
	digestAold := digestA
	digestAold.CreatedAt = at("2026-10-22T16:26:18Z")
	head := func(committed, oid string) *model.PR {
		pr := &model.PR{Repo: infra, Number: 3609, HeadRefOid: oid}
		pr.Commits.Nodes = append(pr.Commits.Nodes, struct {
			Commit model.Commit `json:"commit"`
		}{model.Commit{CommittedDate: at(committed)}})
		return pr
	}
	hd := head("2026-10-22T23:18:45Z", "cccccccccccc")
	mkA := ParseMarker([]model.Comment{queuedA}, cfg)
	check(t, "queued plan re-planned by a later push: re-planned", QueuedPlanState(mkA, []model.Comment{digestAold, queuedA, digestB}, hd, ta) == FateReplanned)
	approveB := human("alice", `/approve `+pidB+` --outside-window="restore the broken route now"`, "2026-10-22T23:34:58Z")
	check(t, "then the new plan approved outside the window: superseded", QueuedPlanState(mkA, []model.Comment{digestAold, queuedA, digestB, approveB}, hd, ta) == FateSuperseded)
	check(t, "queued plan still the live plan: queued", QueuedPlanState(mkA, []model.Comment{digestAold, queuedA}, head("2026-10-22T16:00:00Z", ""), ta) == FateQueued)
	check(t, "no plan in reach: queued", QueuedPlanState(mkA, []model.Comment{queuedA}, hd, ta) == FateQueued)
	check(t, "a marker with no plan-id: queued", QueuedPlanState(&Marker{Night: "2026-10-22"}, []model.Comment{digestB}, hd, ta) == FateQueued)
	meta, _ := json.Marshal(map[string]any{"set_id": pidC, "head_sha": "cccccccccccc",
		"members": []map[string]any{{"stack": "prod/09-web", "plan_id": pidB, "destroys": 0}}})
	setmeta := botC("### plan-set\n<!-- plan-set: "+string(meta)+" -->", "2026-10-22T23:20:00Z")
	check(t, "queued as the current head's plan-set id: queued", QueuedPlanState(&Marker{PlanID: pidC}, []model.Comment{digestB, setmeta}, hd, ta) == FateQueued)

	requeue := qpr(3609, []string{"window:queued"}, map[string]any{"night": "2026-10-22", "plan_id": pid}, "")
	InfoOf(requeue).Stale, InfoOf(requeue).Reapprove = true, true
	check(t, "a stale entry is not window-queued", !IsQueued(requeue, cfg) && HasQueuedLabel(requeue, cfg))
	check(t, "a stale entry asks for a re-approve", InfoOf(requeue).NeedsReapprove())
	movedOn := qpr(3609, []string{"window:queued"}, map[string]any{"night": "2026-10-22", "plan_id": pid}, "")
	InfoOf(movedOn).Stale = true
	check(t, "superseded: out of the queue, no re-approve", !IsQueued(movedOn, cfg) && !InfoOf(movedOn).NeedsReapprove())
	check(t, "no annotation yet: the label alone queues", IsQueued(&model.PR{Labels: labelled("window:queued")}, cfg))
}

// ---- the w key: attend, release, cancel ----

const night = "2026-10-21"

func TestWindowNights(t *testing.T) {
	cfg := testCfg().MaintenanceWindow
	wn := func(me string, issues ...*model.Issue) map[string]*Night { return WindowNights(issues, me, cfg) }
	nights := wn("alice", manifestFor(3600, night, "open", nil, nil,
		human("alice", "/attend", "2026-10-21T18:00:00Z"),
		botC("@alice is attending the night of 2026-10-21. Post `/release` here at 23:00 ET to check in.", "2026-10-21T18:00:40Z"),
		human("mallory", "/attend", "2026-10-21T18:05:00Z"),
		botC("@mallory: only members of @acme/release-approvers can run window commands.", "2026-10-21T18:05:30Z")))
	check(t, "before the freeze, attendees are the confirmed attends", eq(nights[night].Attendees, []string{"alice"}))
	check(t, "my confirmed attend reads attending", nights[night].Mine.Attend == StateAttending)
	check(t, "someone else's refusal isn't mine",
		wn("alice", manifestFor(3600, night, "open", nil, nil, human("mallory", "/attend", "2026-10-21T18:05:00Z")))[night].Mine.Attend == "")
	mal := wn("mallory", manifestFor(3600, night, "open", nil, nil,
		human("mallory", "/attend", "2026-10-21T18:05:00Z"),
		botC("@mallory: only members of @acme/release-approvers can run window commands.", "2026-10-21T18:05:30Z")))[night]
	check(t, "a non-member's refusal lands on their last command", mal.Mine.Attend == StateNotMember && len(mal.Attendees) == 0)
	check(t, "posted, no reply yet", wn("alice", manifestFor(3600, night, "open", nil, nil, human("alice", "/attend", "2026-10-21T18:00:00Z")))[night].Mine.Attend == StatePosted)
	early := wn("alice", manifestFor(3600, night, "frozen", nil, []string{"alice"},
		human("alice", "/release", "2026-10-22T02:50:00Z"),
		botC("`/release` counts from 23:00 ET; post it again then.", "2026-10-22T02:50:30Z")))[night]
	check(t, "an early release reads early (the reply names nobody)", early.Mine.Release == StateEarly)
	done := wn("alice", manifestFor(3600, night, "running", nil, []string{"Alice"},
		human("alice", "/release", "2026-10-22T03:00:10Z"),
		botC("Checked in: @alice. Non-revertible items may start.", "2026-10-22T03:00:40Z")))[night]
	check(t, "after the freeze, attendees are the frozen list (lower-cased)", eq(done.Attendees, []string{"alice"}))
	check(t, "checked in", done.Mine.Release == StateCheckedIn && len(done.CheckedIn) == 1 && done.CheckedIn[0].Login == "alice" &&
		done.CheckedIn[0].At.Equal(at("2026-10-22T03:00:40Z")))
	dup := wn("alice", manifestFor(3601, night, "open", nil, nil), manifestFor(3600, night, "open", nil, nil))
	check(t, "two issues for a night: the lowest number wins", dup[night].Issue == 3600)
	check(t, "attendance text", AttendanceText(done, cfg) == "running; attending: @alice; checked in: @alice 23:00 ET" &&
		AttendanceText(&Night{}, cfg) == "open; attending: nobody")

	custom := testCfg().MaintenanceWindow
	custom.AttendCommand, custom.ReleaseCommand = "/here", "/go"
	n := WindowNights([]*model.Issue{manifestFor(3600, night, "open", nil, nil,
		human("alice", "/here", "2026-10-21T18:00:00Z"),
		botC("`/here` from @alice is after the cutoff for the night of 2026-10-21.", "2026-10-21T18:00:40Z"))}, "alice", custom)[night]
	check(t, "the conductor's replies follow the configured commands", n.Mine.Attend == StateLate)
}

func TestReleaseSpanAndCommandChecks(t *testing.T) {
	cfg := testCfg().MaintenanceWindow
	held := Item{PR: 1, Flag: "scheduled", Revertible: boolp(false), StartUTC: "2026-10-22T03:00:00Z", ReleaseByUTC: "2026-10-22T03:05:00Z"}
	later := Item{PR: 2, Flag: "scheduled", Revertible: boolp(false), StartUTC: "2026-10-22T03:09:00Z", ReleaseByUTC: "2026-10-22T03:14:00Z"}
	old := Item{PR: 3, Flag: "scheduled", Revertible: boolp(false), StartUTC: "2026-10-22T03:02:00Z"}
	rs := func(items ...Item) (time.Time, time.Time) { return ReleaseSpan(&Night{Items: items}, night, cfg) }
	from, until := rs()
	check(t, "release counts from 22:59 EDT", from.Equal(at("2026-10-22T02:59:00Z")) && until.IsZero())
	revertible := held
	revertible.Revertible = boolp(true)
	_, until = rs(revertible)
	check(t, "no held item: no deadline", until.IsZero())
	_, until = rs(later, held)
	check(t, "the first held item's release_by", until.Equal(at("2026-10-22T03:05:00Z")))
	_, until = rs(old, later)
	check(t, "an older manifest falls back to the slot", until.Equal(at("2026-10-22T03:02:00Z")))
	attended := held
	attended.Flag = "attended-only"
	_, until = rs(attended)
	check(t, "an attended-only (rolled) item sets no deadline", until.IsZero())

	cc := func(cmd string, info *Night, me, iso string, item *Item) (bool, string) {
		return CommandCheck(cmd, info, night, me, at(iso), item, cfg)
	}
	openN := WindowNights([]*model.Issue{manifestFor(3600, night, "open", nil, nil)}, "alice", cfg)[night]
	ok, why := cc(CmdAttend, openN, "alice", "2026-10-21T19:00:00Z", nil)
	check(t, "/attend at 15:00 EDT: ok, 6h to the cutoff", ok && strings.Contains(why, "6h00m") && strings.Contains(why, "23:00 ET") && strings.Contains(why, "21:00 ET"))
	ok, why = cc(CmdAttend, openN, "alice", "2026-10-22T01:00:00Z", nil)
	check(t, "/attend at 21:00 EDT: past the cutoff", !ok && strings.Contains(why, "past the 21:00 ET cutoff"))
	attending := WindowNights([]*model.Issue{manifestFor(3600, night, "open", nil, nil,
		human("alice", "/attend", "2026-10-21T18:00:00Z"),
		botC("@alice is attending the night of 2026-10-21.", "2026-10-21T18:00:40Z"))}, "alice", cfg)[night]
	ok, _ = cc(CmdAttend, attending, "alice", "2026-10-21T19:00:00Z", nil)
	check(t, "/attend twice: refused", !ok)
	posted := WindowNights([]*model.Issue{manifestFor(3600, night, "open", nil, nil, human("alice", "/attend", "2026-10-21T18:00:00Z"))}, "alice", cfg)[night]
	ok, why = cc(CmdAttend, posted, "alice", "2026-10-21T19:00:00Z", nil)
	check(t, "/attend posted, no reply: wait", !ok && strings.Contains(why, "is posted"))
	frozen := WindowNights([]*model.Issue{manifestFor(3600, night, "frozen",
		[]map[string]any{{"pr": 1, "flag": "scheduled", "revertible": false, "start_utc": "2026-10-22T03:00:00Z", "release_by_utc": "2026-10-22T03:05:00Z"}},
		[]string{"alice"})}, "alice", cfg)[night]
	ok, why = cc(CmdRelease, frozen, "alice", "2026-10-22T02:58:00Z", nil)
	check(t, "/release at 22:58: too early", !ok && strings.Contains(why, "too early") && strings.Contains(why, "22:59 ET"))
	ok, why = cc(CmdRelease, frozen, "alice", "2026-10-22T02:59:00Z", nil)
	check(t, "/release at 22:59: ok, names the deadline", ok && strings.Contains(why, "23:05 ET"))
	ok, why = cc(CmdRelease, frozen, "alice", "2026-10-22T03:06:00Z", nil)
	check(t, "/release after the deadline: ok, says it stopped waiting", ok && strings.Contains(why, "stopped waiting at 23:05 ET"))
	ok, why = cc(CmdRelease, frozen, "mallory", "2026-10-22T03:00:00Z", nil)
	check(t, "/release from a non-attendee: refused, names who attends", !ok && strings.Contains(why, "@alice"))
	ok, why = cc(CmdRelease, frozen, "alice", "2026-10-22T03:30:00Z", nil)
	check(t, "/release after 23:30: the window closed", !ok && strings.Contains(why, "closed at 23:30 ET"))
	done := WindowNights([]*model.Issue{manifestFor(3600, night, "running", nil, []string{"alice"},
		human("alice", "/release", "2026-10-22T03:00:10Z"), botC("Checked in: @alice.", "2026-10-22T03:00:40Z"))}, "alice", cfg)[night]
	ok, _ = cc(CmdRelease, done, "alice", "2026-10-22T03:01:00Z", nil)
	check(t, "/release after checking in: refused", !ok)
	closed := *openN
	closed.Phase = "closed"
	ok, why = cc(CmdAttend, &closed, "alice", "2026-10-21T19:00:00Z", nil)
	check(t, "a closed night refuses everything", !ok && strings.Contains(why, "over (closed)"))
	ok, _ = cc(CmdCancel, frozen, "alice", "2026-10-22T02:30:00Z", &held)
	check(t, "/window-cancel before the slot: ok", ok)
	dispatched := held
	dispatched.Status = "dispatched"
	ok, why = cc(CmdCancel, frozen, "alice", "2026-10-22T03:01:00Z", &dispatched)
	check(t, "/window-cancel after the slot: refused", !ok && why == "#1 has already started")
	waiting := held
	waiting.Status = "waiting for /release until 2026-10-22T03:05:00Z"
	ok, _ = cc(CmdCancel, frozen, "alice", "2026-10-22T03:01:00Z", &waiting)
	check(t, "/window-cancel while it waits for /release: ok", ok)
	ok, why = cc(CmdAttend, nil, "alice", "2026-10-21T19:00:00Z", nil)
	check(t, "no manifest: refused, says so", !ok && why == "no manifest issue for the night of 2026-10-21 yet")
	ok, why = cc("dance", openN, "alice", "2026-10-21T19:00:00Z", nil)
	check(t, "an unknown command is refused", !ok && strings.Contains(why, "unknown"))
}

// ---- the night header ----

func newApp(cfg *config.Config) (*wftest.App, *Workflow) {
	app := wftest.New(cfg, "alice")
	w := New(cfg.MaintenanceWindow, cfg.TerraformApprove)
	return app, w
}

func TestNightSegs(t *testing.T) {
	cfg := testCfg()
	app, w := newApp(cfg)
	mw := cfg.MaintenanceWindow
	openN := WindowNights([]*model.Issue{manifestFor(3600, night, "open", nil, nil)}, "alice", mw)[night]
	app.SetState(Name, &State{Nights: map[string]*Night{night: openN}, Manifests: map[string]*Manifest{}})
	held := qpr(3544, []string{"window:queued"}, map[string]any{"revertible": false}, "")
	InfoOf(held).Night = night
	app.PRs = []*model.PR{held}
	segs := segsText(w.NightSegs(app, night, at("2026-10-21T19:00:00Z")))
	check(t, "header: a held item with nobody attending asks for /attend", strings.Contains(segs, "needs /attend (W) by 21:00 ET") && strings.Contains(segs, "#3600"))
	segs = segsText(w.NightSegs(app, night, at("2026-10-22T01:20:00Z")))
	check(t, "header: past the cutoff with nobody, it says items roll", strings.Contains(segs, "nobody attending"))
	// 2026-10-21 is a Wednesday: with attended nights on Tuesday and
	// Thursday the night asks for nothing and names the next one
	mw.AttendedDays = []time.Weekday{time.Tuesday, time.Thursday}
	segs = segsText(w.NightSegs(app, night, at("2026-10-21T19:00:00Z")))
	check(t, "header: not an attended night, before the cutoff", strings.Contains(segs, "not an attended night (W attends tonight anyway)") && !strings.Contains(segs, "needs /attend"))
	segs = segsText(w.NightSegs(app, night, at("2026-10-22T01:20:00Z")))
	check(t, "header: not an attended night, past the cutoff", strings.Contains(segs, "not an attended night: held items roll to Thu") && !strings.Contains(segs, "nobody attending"))
	mw.AttendedDays = []time.Weekday{time.Wednesday}
	segs = segsText(w.NightSegs(app, night, at("2026-10-21T19:00:00Z")))
	check(t, "header: an attended night asks as before", strings.Contains(segs, "needs /attend (W) by 21:00 ET"))
	mw.AttendedDays = nil
	segs = segsText(w.NightSegs(app, night, at("2026-10-22T01:30:00Z")))
	check(t, "header: still open past the cutoff's grace: missed freeze, and the recovery", strings.Contains(segs, "missed freeze") &&
		strings.Contains(segs, mw.MissedHint()) && !strings.Contains(segs, "nobody attending"))
	frozen := WindowNights([]*model.Issue{manifestFor(3600, night, "frozen",
		[]map[string]any{{"pr": 1, "flag": "scheduled", "revertible": false, "start_utc": "2026-10-22T03:00:00Z", "release_by_utc": "2026-10-22T03:05:00Z"}},
		[]string{"alice"})}, "alice", mw)[night]
	app.SetState(Name, &State{Nights: map[string]*Night{night: frozen}, Manifests: map[string]*Manifest{}})
	segs = segsText(w.NightSegs(app, night, at("2026-10-22T03:00:00Z")))
	check(t, "header: at 23:00 asks for the /release with the deadline", strings.Contains(segs, "/release now (W) by 23:05 ET") && strings.Contains(segs, "attending: @alice"))
	done := WindowNights([]*model.Issue{manifestFor(3600, night, "running", nil, []string{"alice"},
		human("alice", "/release", "2026-10-22T03:00:10Z"), botC("Checked in: @alice.", "2026-10-22T03:00:40Z"))}, "alice", mw)[night]
	app.SetState(Name, &State{Nights: map[string]*Night{night: done}, Manifests: map[string]*Manifest{}})
	segs = segsText(w.NightSegs(app, night, at("2026-10-22T03:01:00Z")))
	check(t, "header: checked in", strings.Contains(segs, "checked in: @alice") && !strings.Contains(segs, "/release now"))
	check(t, "an unknown night adds nothing", w.NightSegs(app, "2026-12-25", at("2026-10-22T03:01:00Z")) == nil)

	saved := clock.Now
	defer func() { clock.Now = saved }()
	clock.Now = func() time.Time { return at("2026-10-22T00:57:00Z") }
	extra, more := w.HeaderExtra(app, workflow.Row{Kind: "header", Item: "  x", Meta: map[string]any{workflow.NightRow: night}}, 120)
	check(t, "a night header gets the countdown and the attendance", strings.Contains(segsText(extra), "starts in 2h03m") && strings.Contains(segsText(more), "checked in"))
	extra, more = w.HeaderExtra(app, workflow.Row{Kind: "header", Item: "pull requests (2)"}, 120)
	check(t, "a plain header gets nothing", extra == nil && more == nil)
}

// ---- the manifest issue lives under its night ----

func TestManifestRowsAndSections(t *testing.T) {
	cfg := testCfg()
	mw := cfg.MaintenanceWindow
	const mn = "2026-10-26"
	now26 := at("2026-10-27T02:00:00Z") // 22:00 EDT on 10-26
	m3891 := &model.Issue{Repo: infra, Number: 3891, Title: "Window " + mn + " 23:00 ET", Labels: labelled("window-manifest", "do-not-groom", "groomed"), Author: model.Actor{Login: bot}}
	q3922 := qpr(3922, []string{"window:queued", "window:scheduled"}, map[string]any{"night": mn, "revertible": false, "queued_at": "2026-10-26T19:14:00Z"}, "prod/07-warehouse")
	mans26 := map[string]*Manifest{mn: {Night: mn, Phase: "running", Items: []Item{{PR: 3922, Flag: "scheduled", StartUTC: "2026-10-27T03:12:50Z", Status: "scheduled"}}}}
	dupe := &model.Issue{Repo: infra, Number: 3999, Title: "Window " + mn + " 23:00 ET", Labels: labelled("window-manifest"), Author: model.Actor{Login: bot}}
	rows := QueueRows([]*model.PR{q3922}, nil, mans26, now26, []*model.Issue{dupe, m3891}, nil, mw)
	check(t, "manifest row sits right under its night's sub-header, before the PRs",
		eq(rowShape(rows), []string{"header:queued for the maintenance window (1)", "header:window 2026-10-26 23:00 ET, tonight", "issue:3891", "queued:3922"}))
	check(t, "the manifest row knows its night and its phase", rows[2].Meta[workflow.NightRow] == mn && rows[2].Meta["label"] == "manifest running")
	rows = QueueRows(nil, nil, mans26, now26, []*model.Issue{m3891}, nil, mw)
	check(t, "a manifest with no queued PR left keeps its night", eq(rowShape(rows), []string{"header:the maintenance window", "header:window 2026-10-26 23:00 ET, tonight", "issue:3891"}))
	check(t, "showAlone false (filtered out) drops a manifest-only night",
		QueueRows(nil, nil, mans26, now26, []*model.Issue{m3891}, func(*model.Issue) bool { return false }, mw) == nil)
	check(t, "nothing queued, no manifest: no section", QueueRows(nil, nil, map[string]*Manifest{}, now26, nil, nil, mw) == nil)

	app, w := newApp(cfg)
	savedNow := clock.Now
	clock.Now = func() time.Time { return now26 }
	t.Cleanup(func() { clock.Now = savedNow })
	plainIssue := &model.Issue{Repo: infra, Number: 3916, Title: "demo tenant", Author: model.Actor{Login: "bob"}}
	app.IssueList = []*model.Issue{m3891, plainIssue}
	app.PRs = []*model.PR{q3922, {Repo: infra, Number: 3601, Title: "normal"}}
	app.SetState(Name, &State{Manifests: mans26, Nights: map[string]*Night{mn: {Issue: 3891}}})
	check(t, "the issues list leaves the manifest out", w.Claims(workflow.Row{Kind: "issue", Item: m3891}) && !w.Claims(workflow.Row{Kind: "issue", Item: plainIssue}))
	check(t, "the queued PR is claimed, a normal one not", w.Claims(workflow.Row{Kind: "pr", Item: q3922}) && !w.Claims(workflow.Row{Kind: "pr", Item: app.PRs[1]}))
	rows = w.Sections(app, nil, "alice")
	check(t, "the section lists the manifest row then the queued row", eq(rowShape(rows), []string{"header:queued for the maintenance window (1)", "header:window 2026-10-26 23:00 ET, tonight", "issue:3891", "queued:3922"}))
	app.RowList = rows
	check(t, "the summary counts tonight's queue", segsText(w.SummarySegs(app)) == " 1 queued tonight" || strings.HasSuffix(segsText(w.SummarySegs(app)), "1 queued tonight"))
	app.RowList = nil
	check(t, "nothing queued tonight: no chip (a count of nothing is left out)", len(w.SummarySegs(app)) == 0)
	app.RowList = rows
	app.ViewName = "list"
	app.Sel = 2
	n, pr := w.Target(app)
	check(t, "w on the manifest row acts on its night, with no PR", n == mn && pr == nil)
	app.ViewName, app.DetailItm = "detail", m3891
	n, pr = w.Target(app)
	check(t, "w in the manifest's detail view acts on its night", n == mn && pr == nil)
	app.DetailItm = &model.PR{Repo: infra, Number: 3922}
	n, pr = w.Target(app)
	check(t, "w in a queued PR's detail view finds the listed PR", n == mn && pr == q3922)
	check(t, "filtering for a queued PR keeps its night's manifest row", eq(rowShape(w.Sections(app, []string{"3922"}, "alice")), rowShape(rows)))
	check(t, "the filter matches the stack", len(w.Sections(app, []string{"warehouse"}, "alice")) == 4 && w.SearchText(workflow.Row{Kind: RowKind, Item: q3922}) == "prod/07-warehouse")
	check(t, "a filter matching neither drops everything", w.Sections(app, []string{"nothing-matches"}, "alice") == nil)
}

// ---- application releases in the window ----

type releases []*model.PR

func (r releases) QueuedForWindow() []*model.PR { return r }

func TestReleases(t *testing.T) {
	cfg := testCfg()
	mw := cfg.MaintenanceWindow
	const mn = "2026-10-26"
	now26 := at("2026-10-27T02:00:00Z")
	rel42 := &model.PR{Repo: portal, Number: 42, Title: "Release portal 2026-10-27", HeadRefName: "release/2026-10-27",
		Author: model.Actor{Login: "bob"}, ReviewDecision: "APPROVED", Labels: labelled("window:queued", "window:scheduled")}
	tf42 := qpr(42, []string{"window:queued", "window:scheduled"}, map[string]any{"night": mn, "revertible": true, "queued_at": "2026-10-26T19:00:00Z"}, "prod/07-warehouse")
	relItem := Item{ID: "rel:web-portal#42", Kind: "app", Repo: "web-portal", PR: 42, Flag: "scheduled", StartUTC: "2026-10-27T03:04:00Z", Status: "scheduled", Revertible: boolp(true)}
	tfItem := Item{ID: "pr42", Kind: "tf", PR: 42, Flag: "scheduled", StartUTC: "2026-10-27T03:00:00Z", Status: "scheduled", Revertible: boolp(true)}
	mans := map[string]*Manifest{mn: {Night: mn, Phase: "frozen", Items: []Item{tfItem, relItem}}}
	check(t, "itemRef: repo+pr, rel: id with and without owner, plain",
		itemRef(relItem) == ref{"web-portal", 42} && itemRef(Item{ID: "rel:acme/x#7"}) == ref{"x", 7} &&
			itemRef(Item{ID: "rel:x#7"}) == ref{"x", 7} && itemRef(tfItem) == ref{"", 42})
	check(t, "prRef distinguishes a release from a manifest-repo PR of the same number", prRef(rel42, mw) == ref{"web-portal", 42} && prRef(tf42, mw) == ref{"", 42})
	_, it := WindowItem(rel42, mans, mw)
	_, it2 := WindowItem(tf42, mans, mw)
	check(t, "WindowItem picks the release's own item, not the same-numbered tf item", it != nil && it.ID == "rel:web-portal#42" && it2 != nil && it2.ID == "pr42")
	p, _ := Place(rel42, mans, now26, mw)
	check(t, "a scheduled release is placed on its night with its slot", p.Night == mn && p.Status == "scheduled 23:04 ET")
	m3891 := &model.Issue{Repo: infra, Number: 3891, Title: "Window " + mn + " 23:00 ET", Labels: labelled("window-manifest"), Author: model.Actor{Login: bot}}
	rows := QueueRows([]*model.PR{tf42}, []*model.PR{rel42}, mans, now26, []*model.Issue{m3891}, nil, mw)
	check(t, "a queued release keeps its own row kind under the night",
		eq(rowShape(rows), []string{"header:queued for the maintenance window (2)", "header:window 2026-10-26 23:00 ET, tonight", "issue:3891", "queued:42", "release:42"}))

	app, w := newApp(cfg)
	savedNow := clock.Now
	clock.Now = func() time.Time { return now26 }
	t.Cleanup(func() { clock.Now = savedNow })
	check(t, "/window-cancel on a release names the manifest's rel: id",
		w.CancelText(rel42, &relItem) == "/window-cancel rel:web-portal#42" && w.CancelText(rel42, nil) == "/window-cancel rel:web-portal#42" &&
			w.CancelText(tf42, &tfItem) == "/window-cancel #42")
	app.PRs = []*model.PR{tf42}
	app.IssueList = []*model.Issue{m3891}
	app.SetState(ReleaseState, releases{rel42}) // the release workflow lists only what it queues
	app.SetState(Name, &State{Manifests: mans, Nights: map[string]*Night{mn: {Issue: 3891, Phase: "frozen", Items: []Item{tfItem, relItem}}}})
	rows = w.Sections(app, nil, "alice")
	check(t, "the queued release sits under its night", eq(rowShape(rows), []string{"header:queued for the maintenance window (2)", "header:window 2026-10-26 23:00 ET, tonight", "issue:3891", "queued:42", "release:42"}))
	app.RowList, app.ViewName, app.Sel = rows, "list", 4
	n, pr := w.Target(app)
	check(t, "w on a queued release row acts on its night and PR", n == mn && pr == rel42)
	w.AfterApply(app)
	check(t, "a queued release makes the worker fetch the manifests", w.relQueued.Load())
	check(t, "and pulls the next refresh in, since this pass skipped them", len(app.Soon) == 1)
	w.AfterApply(app)
	check(t, "still queued: no second early refresh", len(app.Soon) == 1)
	app.SetState(ReleaseState, releases{})
	w.AfterApply(app)
	check(t, "nothing queued, nothing scheduled: no manifests", !w.relQueued.Load())
	app.SetState(ReleaseState, scheduledOnly{rel42})
	w.AfterApply(app)
	check(t, "a scheduled release alone keeps the manifests read", w.relQueued.Load())
}

func TestManifestsReadFromTheFirstRefresh(t *testing.T) {
	c := &config.Config{MaintenanceWindow: wftest.Window()}
	check(t, "no release workflow: manifests wait for a queued PR", !fromConfig(c).relQueued.Load())
	c.ReleasePR = config.DefaultReleasePR()
	check(t, "releases on: the first refresh reads the manifests", fromConfig(c).relQueued.Load())
}

// scheduledOnly is a release state with a release on a manifest and
// nothing queued.
type scheduledOnly []*model.PR

func (s scheduledOnly) QueuedForWindow() []*model.PR    { return nil }
func (s scheduledOnly) ScheduledForWindow() []*model.PR { return s }

// ---- refresh and the w key end to end ----

func TestRefreshAnnotateApply(t *testing.T) {
	cfg := testCfg()
	app, w := newApp(cfg)
	queued := &model.PR{Repo: infra, Number: 3544, Title: "queued thing", Labels: labelled("window:queued"), HeadRefOid: "h1"}
	queued.Commits.Nodes = append(queued.Commits.Nodes, struct {
		Commit model.Commit `json:"commit"`
	}{model.Commit{CommittedDate: at("2026-10-21T16:00:00Z")}})
	normal := &model.PR{Repo: infra, Number: 3601, Title: "normal"}
	app.Fake.Comments = map[model.Ident][]model.Comment{queued.Ident(): {digestA, markerComment(night, false, "2026-10-21T16:31:00Z", bot)}}
	app.Fake.Labelled = map[model.Repo]map[string][]*model.Issue{infra: {"window-manifest": {
		manifestFor(3600, night, "open", nil, nil, human("alice", "/attend", "2026-10-21T18:00:00Z"),
			botC("@alice is attending the night of 2026-10-21.", "2026-10-21T18:00:40Z"))}}}
	prs := []*model.PR{normal, queued}
	st, warns, _ := w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, prs, nil)
	w.Annotate(prs, nil, st)
	check(t, "no warnings", len(warns) == 0)
	info := InfoOf(queued)
	check(t, "the queued PR is annotated with its marker and stack", info != nil && info.Marker != nil && info.Marker.Night == night &&
		info.Stack == "staging/15-canary" && !info.Stale && !info.Reapprove)
	check(t, "the normal PR is left alone", InfoOf(normal) == nil)
	w.Apply(app, st)
	got := w.state(app)
	check(t, "manifests and nights land in the state", got.Manifests[night] != nil && got.Nights[night] != nil &&
		got.Nights[night].Issue == 3600 && got.Nights[night].Mine.Attend == StateAttending)
	check(t, "the manifests were read from the manifest repo", app.Fake.Reads["labelled"] == 1 && app.Fake.Reads["comments"] == 1)

	st, _, _ = w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, []*model.PR{normal}, nil)
	check(t, "nothing queued: nothing fetched", app.Fake.Reads["labelled"] == 1 && len(st.(*State).Manifests) == 0)
	app.Fake.Fail["labelled"] = errors.New("GET -> 403")
	st, warns, _ = w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, prs, nil)
	check(t, "manifests unreadable: a warning, the PRs still annotated", len(warns) == 1 && len(st.(*State).infos) == 1)
	delete(app.Fake.Fail, "labelled")
	app.Fake.Fail["comments"] = errors.New("GET -> 403")
	st, _, _ = w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, prs, nil)
	check(t, "comments unreadable: the PR shows its label only", len(st.(*State).infos) == 0)
	before := w.state(app)
	w.Apply(app, nil)
	check(t, "a nil state (a refresh cut short) keeps the last one", w.state(app) == before && w.state(app).Nights != nil)

	// a re-planned queue entry: the label stays, the PR needs a fresh approve
	delete(app.Fake.Fail, "comments")
	digestB := botC("### plan `prod/09-web`\n\nPlan-id: `"+pidB+"`", "2026-10-22T23:19:44Z")
	queued.Commits.Nodes[0].Commit.CommittedDate = at("2026-10-22T23:18:45Z")
	app.Fake.Comments[queued.Ident()] = []model.Comment{digestA, markerComment("2026-10-22", true, "2026-10-22T16:33:40Z", bot), digestB}
	st, _, _ = w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, prs, nil)
	w.Annotate(prs, nil, st)
	check(t, "a stale entry is not queued and asks for a re-approve", !IsQueued(queued, cfg.MaintenanceWindow) && InfoOf(queued).Reapprove &&
		!w.Claims(workflow.Row{Kind: "pr", Item: queued}))
}

func TestDoWindow(t *testing.T) {
	cfg := testCfg()
	for _, tc := range []struct {
		pick   int
		cmd    string
		launch bool
		phase  string
	}{{1, "/release", true, "frozen"}, {0, "/attend", false, "open"}} {
		app, w := newApp(cfg)
		app.ViewName, app.DetailItm = "list", nil
		app.Picks, app.Confirms = []int{tc.pick}, []bool{true}
		frozen := WindowNights([]*model.Issue{manifestFor(4040, "2026-10-28", tc.phase, nil, []string{"alice"})}, "alice", cfg.MaintenanceWindow)["2026-10-28"]
		app.SetState(Name, &State{Nights: map[string]*Night{"2026-10-28": frozen}, Manifests: map[string]*Manifest{}})
		saved := clock.Now
		clock.Now = func() time.Time { return at("2026-10-28T14:00:00Z") } // 10:00 ET
		if tc.cmd == "/release" {
			clock.Now = func() time.Time { return at("2026-10-29T03:00:00Z") } // 23:00 ET
		}
		w.DoWindow(app)
		clock.Now = saved
		check(t, "w: "+tc.cmd+" posts on the manifest", len(app.Fake.CommentsPosted) == 1 && app.Fake.CommentsPosted[0].Number == 4040 &&
			app.Fake.CommentsPosted[0].Body == tc.cmd && app.Fake.CommentsPosted[0].Repo == infra)
		check(t, "w: "+tc.cmd+" launches or celebrates", (app.Launched == 1) == tc.launch && (len(app.Celebrated) == 1) == !tc.launch)
		check(t, "w: the menu names the night and the attendance", strings.HasPrefix(app.Menus[0][0], "window 2026-10-28 23:00 ET, manifest #4040: "+tc.phase+"; attending: "))
		check(t, "w: the question names the manifest", strings.Contains(app.Questions[0], "post "+tc.cmd+" on manifest #4040 (window 2026-10-28 23:00 ET)?"))
		check(t, "w: the reply is fetched soon", len(app.Refreshes) == 1 && len(app.Soon) == 1 && app.Soon[0] == 45*time.Second)
		now := app.State(Name).(*State).Nights["2026-10-28"]
		check(t, "w: the command reads posted until the conductor replies", now.Mine.Get(strings.TrimPrefix(tc.cmd, "/")) == StatePosted)
		check(t, "w: ...in a new night, not written under the UI", frozen.Mine.Get(strings.TrimPrefix(tc.cmd, "/")) == "")
	}

	app, w := newApp(cfg)
	app.ViewName, app.DetailItm = "list", nil
	app.Picks, app.Confirms = []int{1}, []bool{true}
	frozen := WindowNights([]*model.Issue{manifestFor(4040, "2026-10-28", "frozen", nil, []string{"alice"})}, "alice", cfg.MaintenanceWindow)["2026-10-28"]
	app.SetState(Name, &State{Nights: map[string]*Night{"2026-10-28": frozen}, Manifests: map[string]*Manifest{}})
	app.Fake.Fail["comment"] = errors.New("POST -> 500: boom")
	saved := clock.Now
	clock.Now = func() time.Time { return at("2026-10-29T03:00:00Z") }
	w.DoWindow(app)
	check(t, "w: a failed /release never launches", app.Launched == 0 && strings.HasPrefix(app.Last(), "fail: /release NOT posted"))

	app, w = newApp(cfg)
	app.ViewName, app.DetailItm = "list", nil
	app.SetState(Name, &State{Nights: map[string]*Night{"2026-10-28": frozen}, Manifests: map[string]*Manifest{}})
	app.Picks = []int{1}
	clock.Now = func() time.Time { return at("2026-10-28T14:00:00Z") }
	w.DoWindow(app)
	check(t, "w: a command the conductor would bounce is not posted", len(app.Fake.CommentsPosted) == 0 && strings.HasPrefix(app.Last(), "notice: /release not posted: too early"))
	check(t, "w: the menu marks it (not now)", strings.Contains(app.Menus[0][2], "/release (not now)"))
	app.Picks = []int{2}
	w.DoWindow(app)
	check(t, "w: the last entry opens the manifest", len(app.Opened) == 1 && app.Opened[0] == "infra#4040:issue")
	app.Picks = []int{-1}
	w.DoWindow(app)
	check(t, "w: Esc posts nothing", strings.HasPrefix(app.Last(), "notice: window: nothing posted"))
	app.Picks, app.Confirms = []int{0}, []bool{false}
	w.DoWindow(app)
	check(t, "w: declining posts nothing", strings.HasPrefix(app.Last(), "notice: /attend not posted"))
	clock.Now = saved

	app, w = newApp(cfg)
	app.ViewName, app.DetailItm = "list", nil
	w.DoWindow(app)
	check(t, "w with nothing queued says so", app.Last() == "notice: nothing is queued for a maintenance window")
	q := qpr(7, []string{"window:queued"}, nil, "")
	InfoOf(q).Night = "2026-12-01"
	app.PRs = []*model.PR{q}
	app.RowList = []workflow.Row{{Kind: RowKind, Item: q}}
	app.Sel = 0
	w.DoWindow(app)
	check(t, "w on a night without a manifest says so", app.Last() == "notice: no manifest issue for the night of 2026-12-01 yet (r refreshes)")
	keys := w.Keys()
	check(t, "W is bound in the list, a PR's detail and an issue's (the manifest's own)", len(keys) == 3 && keys[0].Ch == "W" && keys[0].View == "list" && keys[1].View == "detail" && keys[2].View == "issue" && keys[0].Label == "window")
}

// ---- rows, legend, help ----

func TestQueuedRowRendering(t *testing.T) {
	cfg := testCfg()
	app, w := newApp(cfg)
	rk := w.RowKinds()[RowKind]
	q := qpr(3544, []string{"window:queued"}, map[string]any{"night": night, "revertible": false}, "staging/15-canary-web-01")
	InfoOf(q).Status = "scheduled 23:04 ET"
	rows := []workflow.Row{{Kind: RowKind, Item: q}}
	for _, width := range []int{40, 60, 80, 120, 200} {
		L := rk.Layout(app, rows, width, 5, 0)
		segs := rk.Segs(app, rows[0], L, width, 0)
		check(t, fmt.Sprintf("the queued row fits at %d columns", width), 2+text.SegsWidth(segs) <= width-1)
		if width >= 120 {
			check(t, "wide: stack and revertibility shown", L["stack"] == 24 && L["rev"] > 0 && strings.Contains(segsText(segs), "attended night needed") &&
				strings.Contains(segsText(segs), "staging/15-canary-web-01"))
		}
		if width == 40 {
			_, hasRev := L["rev"]
			check(t, "40 columns: the revertibility column is dropped first", !hasRev)
		}
	}
	segs := rk.Segs(app, rows[0], rk.Layout(app, rows, 120, 5, 0), 120, 0)
	check(t, "a scheduled row wears the scheduled chip", segs[2].Style == "cap:chip.sched" || segsText(segs[2:5]) != "")
	styles := map[string]bool{}
	for _, s := range segs {
		styles[s.Style] = true
	}
	check(t, "scheduled chip and attend style", styles["chip.sched"] && styles["rev.attend"] && styles["title"])
	InfoOf(q).Status = "rolled: no attendee"
	segs = rk.Segs(app, rows[0], rk.Layout(app, rows, 120, 5, 0), 120, 0)
	styles = map[string]bool{}
	for _, s := range segs {
		styles[s.Style] = true
	}
	check(t, "a rolled row wears the rolled chip", styles["chip.rolled"])
	check(t, "the row's title", rk.Title(rows[0]) == "PR 3544" && rk.Icon == "queued")

	legend := segsText(w.LegendRows()[0])
	check(t, "the legend shows the chips with the configured start", strings.Contains(legend, "scheduled 23:00 ET") && strings.Contains(legend, "attended night needed"))
	help := w.HelpRows()
	check(t, "the help row names the configured commands", len(help) == 1 && help[0][0] == "window" && strings.Contains(help[0][1], "/attend, /release or /window-cancel"))
	check(t, "the conductor is a bot", len(w.BotLogins()) == 1 && w.BotLogins()[0] == bot)
	check(t, "the workflow answers the night phrase and the release span for other workflows",
		w.QueueNightPhrase(at("2026-10-22T22:00:00Z")) == "tonight's" && w.InReleaseWindow(at("2026-10-22T03:05:00Z")))
	var _ workflow.Workflow = w
}

// TestManifestItem: another workflow asks for a release's item by repo
// and number; the newest night that lists it answers, with the night
// from the title when the block has none, and final read through.
func TestManifestItem(t *testing.T) {
	cfg := testCfg().MaintenanceWindow
	mans := ParseManifests([]*model.Issue{
		manifestFor(3600, "2026-10-21", "done", []map[string]any{{"repo": "acme/web-portal", "pr": 42, "status": "rolled — slot passed", "final": true}}, nil),
		manifestFor(3601, "2026-10-22", "frozen", []map[string]any{{"repo": "acme/web-portal", "pr": 42, "status": "", "start_utc": "2026-10-23T03:05:00Z"}}, nil),
		manifestIssue(3602, map[string]any{"items": []any{map[string]any{"repo": "acme/api", "pr": 7, "status": "verified", "final": true}}}, "Window 2026-10-20 23:00 ET", "window-manifest"),
	}, cfg)
	s := &State{Manifests: mans}
	it, ok := s.ManifestItem("web-portal", 42)
	check(t, "the newest night answers", ok && it.Night == "2026-10-22" && it.Phase == "frozen" && it.StartUTC == "2026-10-23T03:05:00Z" && it.Issue == 3601 && it.Final == nil)
	it, ok = s.ManifestItem("api", 7)
	check(t, "the night from the title, final read", ok && it.Night == "2026-10-20" && it.Status == "verified" && it.Final != nil && *it.Final)
	_, ok = s.ManifestItem("web-portal", 4)
	check(t, "#4 is not #42", !ok)
	_, ok = (*State)(nil).ManifestItem("web-portal", 42)
	check(t, "no state, no item", !ok)
}

// TestCancelARelease: a release queued by its approval carries no
// queued label (the conductor labels it scheduled at the freeze), and w
// still offers /window-cancel rel:<repo>#<n> on it, from its row under
// the night and from its detail view. Before the freeze the manifest
// does not list it yet, and the menu says what takes it out instead.
func TestCancelARelease(t *testing.T) {
	cfg := testCfg()
	const mn = "2026-10-26"
	rel42 := &model.PR{Repo: portal, Number: 42, Title: "Release portal 2026-10-27", HeadRefName: "release/2026-10-27",
		Author: model.Actor{Login: "bob"}, ReviewDecision: "APPROVED", Labels: labelled("window:scheduled")}
	relItem := Item{ID: "rel:web-portal#42", Kind: "app", Repo: "web-portal", PR: 42, Flag: "scheduled", StartUTC: "2026-10-27T03:04:00Z", Status: "scheduled", Revertible: boolp(true)}
	m3891 := &model.Issue{Repo: infra, Number: 3891, Title: "Window " + mn + " 23:00 ET", Labels: labelled("window-manifest"), Author: model.Actor{Login: bot}}
	saved := clock.Now
	t.Cleanup(func() { clock.Now = saved })

	// frozen, 22:00 ET: the release is an item of the manifest
	clock.Now = func() time.Time { return at("2026-10-27T02:00:00Z") }
	app, w := newApp(cfg)
	app.IssueList = []*model.Issue{m3891}
	app.SetState(ReleaseState, releases{rel42})
	frozen := WindowNights([]*model.Issue{manifestFor(3891, mn, "frozen", []map[string]any{{"id": "rel:web-portal#42", "kind": "app", "repo": "web-portal", "pr": 42, "flag": "scheduled", "start_utc": "2026-10-27T03:04:00Z", "status": "scheduled", "revertible": true}}, nil)}, "alice", cfg.MaintenanceWindow)[mn]
	app.SetState(Name, &State{Manifests: map[string]*Manifest{mn: {Night: mn, Phase: "frozen", Items: []Item{relItem}}}, Nights: map[string]*Night{mn: frozen}})
	rows := w.Sections(app, nil, "alice")
	check(t, "the release sits under its night", eq(rowShape(rows), []string{"header:queued for the maintenance window (1)", "header:window 2026-10-26 23:00 ET, tonight", "issue:3891", "release:42"}))
	app.RowList, app.ViewName, app.Sel = rows, "list", 3
	n, pr := w.Target(app)
	check(t, "w on a release row without the queued label still targets it", n == mn && pr == rel42)
	app.Picks, app.Confirms = []int{2}, []bool{true}
	w.DoWindow(app)
	check(t, "w offers and posts /window-cancel rel:<repo>#<n> on the manifest", len(app.Fake.CommentsPosted) == 1 &&
		app.Fake.CommentsPosted[0].Number == 3891 && app.Fake.CommentsPosted[0].Body == "/window-cancel rel:web-portal#42")
	app.ViewName, app.DetailItm = "detail", &model.PR{Repo: portal, Number: 42}
	n, pr = w.Target(app)
	check(t, "w in the release's detail view targets it too", n == mn && pr == rel42)

	// open, 14:00 ET: the freeze has not listed it yet
	clock.Now = func() time.Time { return at("2026-10-26T18:00:00Z") }
	app, w = newApp(cfg)
	app.IssueList = []*model.Issue{m3891}
	app.SetState(ReleaseState, releases{rel42})
	open := WindowNights([]*model.Issue{manifestFor(3891, mn, "open", nil, nil)}, "alice", cfg.MaintenanceWindow)[mn]
	app.SetState(Name, &State{Manifests: map[string]*Manifest{mn: {Night: mn}}, Nights: map[string]*Night{mn: open}})
	app.RowList, app.ViewName = w.Sections(app, nil, "alice"), "list"
	app.Sel = len(app.RowList) - 1
	app.Picks = []int{2}
	w.DoWindow(app)
	check(t, "before the freeze the cancel is marked and says what works instead",
		len(app.Menus) == 1 && strings.Contains(app.Menus[0][3], "(not now)") && strings.Contains(app.Menus[0][3], "Request changes"))
	check(t, "and nothing is posted", len(app.Fake.CommentsPosted) == 0 && strings.Contains(app.Last(), "joins the manifest at the 21:00"))

	// no manifest issue for the night yet
	app.SetState(Name, &State{Manifests: map[string]*Manifest{}, Nights: map[string]*Night{}})
	app.IssueList = nil
	app.RowList = w.Sections(app, nil, "alice")
	app.Sel = len(app.RowList) - 1
	w.DoWindow(app)
	check(t, "with no manifest the notice says what takes a release out", strings.Contains(app.Last(), "Request changes"))
}

// TestDoWindowGuard (#24): w refuses to post a window command as
// someone outside approvers_team, before the confirm.
func TestDoWindowGuard(t *testing.T) {
	workflow.ResetMembershipCache()
	t.Cleanup(workflow.ResetMembershipCache)
	cfg := testCfg()
	cfg.GitHub.ApproversTeam = "acme/release-approvers"
	app, w := newApp(cfg)
	app.Fake.Teams = map[string][]string{"acme/release-approvers": {"carol"}}
	app.ViewName, app.DetailItm = "list", nil
	app.Picks, app.Confirms = []int{0}, []bool{true}
	open := WindowNights([]*model.Issue{manifestFor(4040, "2026-10-28", "open", nil, nil)}, "alice", cfg.MaintenanceWindow)["2026-10-28"]
	app.SetState(Name, &State{Nights: map[string]*Night{"2026-10-28": open}, Manifests: map[string]*Manifest{}})
	saved := clock.Now
	clock.Now = func() time.Time { return at("2026-10-28T14:00:00Z") }
	w.DoWindow(app)
	clock.Now = saved
	check(t, "w: nothing posted by a non-member", len(app.Fake.CommentsPosted) == 0 && len(app.Questions) == 0)
	check(t, "w: the refusal names the login and the team", strings.Contains(app.Last(), "/attend not posted: alice is not in @acme/release-approvers"))
}

// ---- the night's later rules ----

func TestMissedFreeze(t *testing.T) {
	mw := testCfg().MaintenanceWindow
	open := WindowNights([]*model.Issue{manifestFor(3600, night, "open", nil, nil)}, "alice", mw)[night]
	check(t, "before the cutoff: not missed", !MissedFreeze(open, night, at("2026-10-21T23:00:00Z"), mw))
	check(t, "inside the grace: not missed", !MissedFreeze(open, night, at("2026-10-22T01:29:00Z"), mw))
	check(t, "open after the grace: missed", MissedFreeze(open, night, at("2026-10-22T01:30:00Z"), mw))
	frozen := WindowNights([]*model.Issue{manifestFor(3600, night, "frozen", nil, []string{"alice"})}, "alice", mw)[night]
	check(t, "frozen: the freeze ran", !MissedFreeze(frozen, night, at("2026-10-22T03:00:00Z"), mw))
	marked := WindowNights([]*model.Issue{manifestFor(3600, night, "open", nil, nil,
		botC("**MISSED FREEZE**: the manifest is still open; nothing fires tonight.", "2026-10-22T03:00:05Z"))}, "alice", mw)[night]
	check(t, "the conductor's comment: missed", marked.MissedMarker && MissedFreeze(marked, night, at("2026-10-22T03:01:00Z"), mw))
	human := WindowNights([]*model.Issue{manifestFor(3600, night, "frozen", nil, []string{"alice"},
		human("bob", "is this a MISSED FREEZE?", "2026-10-22T03:00:05Z"))}, "alice", mw)[night]
	check(t, "a person's words are not the conductor's", !human.MissedMarker)
	none := *mw
	none.MissedFreezeGraceMins = 0
	check(t, "grace 0: only the comment counts", !MissedFreeze(open, night, at("2026-10-22T05:00:00Z"), &none) && MissedFreeze(marked, night, at("2026-10-22T05:00:00Z"), &none))
	closed := *marked
	closed.Phase = "closed"
	check(t, "a closed night is over, not missed", !MissedFreeze(&closed, night, at("2026-10-22T05:00:00Z"), mw))

	ok, why := CommandCheck(CmdRelease, marked, night, "alice", at("2026-10-22T03:01:00Z"), nil, mw)
	check(t, "/release on a missed night: refused with the recovery", !ok && strings.Contains(why, "missed freeze") && strings.Contains(why, mw.MissedHint()))
	ok, _ = CommandCheck(CmdCancel, marked, night, "alice", at("2026-10-22T03:01:00Z"), nil, mw)
	check(t, "/window-cancel stays offered", ok)
	hinted := *mw
	hinted.MissedFreezeHint = "page the on-call to run it by hand"
	_, why = CommandCheck(CmdRelease, marked, night, "alice", at("2026-10-22T03:01:00Z"), nil, &hinted)
	check(t, "the configured hint", strings.Contains(why, "page the on-call"))
}

func TestCloserAndLateSkip(t *testing.T) {
	mw := *testCfg().MaintenanceWindow
	frozen := WindowNights([]*model.Issue{manifestFor(3600, night, "running", nil, []string{"alice"})}, "alice", &mw)[night]
	check(t, "no closer configured: nothing", Closing(frozen, night, at("2026-10-22T03:40:00Z"), &mw) == "")
	mw.Closer = &clock.HM{H: 23, M: 46}
	check(t, "inside the window: nothing", Closing(frozen, night, at("2026-10-22T03:20:00Z"), &mw) == "")
	check(t, "after the end, before the closer", Closing(frozen, night, at("2026-10-22T03:40:00Z"), &mw) == "closes at 23:46 ET")
	check(t, "after the closer", Closing(frozen, night, at("2026-10-22T03:50:00Z"), &mw) == "closer late (due 23:46 ET)")
	ran := *frozen
	ran.Phase = "closed"
	check(t, "closed: nothing", Closing(&ran, night, at("2026-10-22T03:50:00Z"), &mw) == "")

	mw.LateSkip = &clock.HM{H: 23, M: 10}
	ok, why := CommandCheck(CmdRelease, frozen, night, "alice", at("2026-10-22T03:01:00Z"), nil, &mw)
	check(t, "/release names the late skip", ok && strings.Contains(why, "nothing new starts after 23:10 ET"))
}

func TestReCutAfterTheFreeze(t *testing.T) {
	cfg := testCfg().MaintenanceWindow
	pr := qpr(3544, []string{"window:queued", "window:scheduled"}, map[string]any{"night": "2026-10-21"}, "")
	pr.HeadRefOid = "bbbb2222cccc3333"
	mans := func(head string) map[string]*Manifest {
		return map[string]*Manifest{"2026-10-21": {Night: "2026-10-21", Items: []Item{{PR: 3544, Flag: "scheduled",
			StartUTC: "2026-10-22T03:04:00Z", HeadSHA: head}}}}
	}
	p, _ := Place(pr, mans("aaaa1111"), at("2026-10-22T02:00:00Z"), cfg)
	check(t, "a head moved after the freeze: rolled, re-cut", p.Status == RecutStatus)
	p, _ = Place(pr, mans("bbbb2222"), at("2026-10-22T02:00:00Z"), cfg)
	check(t, "the frozen head (short sha) still: scheduled", p.Status == "scheduled 23:04 ET")
	p, _ = Place(pr, mans(""), at("2026-10-22T02:00:00Z"), cfg)
	check(t, "no head on the item: scheduled", p.Status == "scheduled 23:04 ET")
	it := parseItem(obj{"id": []byte(`"rel:web#3"`), "head_sha": []byte(`"abc123"`)})
	check(t, "head_sha is parsed", it.HeadSHA == "abc123")
}

func TestTitleMatchesAnyStartTime(t *testing.T) {
	mw := *testCfg().MaintenanceWindow
	mw.ManifestTitle = "Window {night} 22:00 ET"
	for title, want := range map[string]string{
		"Window 2026-10-21 22:00 ET": "2026-10-21",
		"Window 2026-10-21 23:00 ET": "2026-10-21", // a manifest opened before the start moved
		"Window 2026-10-21 ET":       "",
		"Window 2026-10-21 23:00 UK": "",
	} {
		got, _ := mw.MatchNight(title)
		check(t, "literal start time: "+title, got == want)
	}
	mw.ManifestTitle = "Window {night} {hhmm} ET"
	check(t, "{hhmm} renders the start", mw.Title("2026-10-21") == "Window 2026-10-21 23:00 ET")
	got, _ := mw.MatchNight("Window 2026-10-21 01:15 ET")
	check(t, "{hhmm} matches any HH:MM", got == "2026-10-21")
}

// TestNightStrip: a night's manifest row draws the window as a rule with
// a mark per slot, in order and in the room given; a done night, or one
// with no slot outside the window, draws nothing.
func TestNightStrip(t *testing.T) {
	cfg := testCfg()
	_, w := newApp(cfg)
	mw := cfg.MaintenanceWindow
	const mn = "2026-10-26"
	start, _ := WallToUTC(mn, mw.Start, mw)
	end, _ := WallToUTC(mn, mw.End, mw)
	iso := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	yes, no := true, false
	night := &Night{Issue: 3891, Phase: "running", Items: []Item{
		{PR: 1, Flag: "scheduled", StartUTC: iso(start), Status: "applied", Final: &yes},
		{PR: 2, Flag: "scheduled", StartUTC: iso(start), Status: "failed", Final: &yes},
		{PR: 3, Flag: "scheduled", StartUTC: iso(end.Add(-5 * time.Minute)), Status: "scheduled", Final: &no},
	}}
	mid := start.Add(end.Sub(start) / 3)
	segs := w.stripSegs(night, mn, mid, 60)
	s := segsText(segs)
	check(t, "the strip fits its room", text.SegsWidth(segs) <= 60 && text.SegsWidth(segs) > 20)
	check(t, "it starts at the window's start and ends at its end", strings.HasPrefix(s, mw.Start.String()+" ") && strings.Contains(s, mw.End.String()))
	styles := map[string]bool{}
	for _, sg := range segs {
		styles[sg.Style] = true
	}
	check(t, "done, failed, scheduled and now each show", styles["ci.pass"] && styles["ci.fail"] && styles["ci.run"] && styles["sum.attn"])
	check(t, "a done night draws nothing", w.stripSegs(&Night{Phase: "closed", Items: night.Items}, mn, mid, 60) == nil)
	check(t, "no slots, the window not open: nothing", w.stripSegs(&Night{Phase: "open"}, mn, start.Add(-6*time.Hour), 60) == nil)
	check(t, "too narrow: nothing", w.stripSegs(night, mn, mid, 14) == nil)
}

// TestNightLabelPastAndDST: a manifest still open after midnight is last
// night's; a night past the fall-back is labeled with its own zone.
func TestNightLabelPastAndDST(t *testing.T) {
	cfg := config.DefaultMaintenanceWindow()
	cfg.TZLabel = ""
	cfg.Timezone = "America/New_York"
	now := at("2026-10-29T04:30:00Z") // 00:30 EDT on the 29th
	check(t, "yesterday's night reads last night", strings.HasSuffix(NightLabel("2026-10-28", now, cfg), ", last night"))
	check(t, "today's night reads tonight", strings.HasSuffix(NightLabel("2026-10-29", now, cfg), ", tonight"))
	sat := at("2026-10-31T16:00:00Z") // Saturday, EDT; New York falls back 2026-11-01
	check(t, "Sunday's 23:00 after the fall-back says EST", strings.Contains(NightLabel("2026-11-01", sat, cfg), " EST, tomorrow night"))
	check(t, "tonight's says EDT", strings.Contains(NightLabel("2026-10-31", sat, cfg), " EDT, tonight"))
}

// TestNightStripAcrossTheFallBack: a window that crosses midnight on the
// night the clocks fall back ends at its wall clock (03:00 EST), not 24
// hours after the night's 03:00 EDT, an hour early.
func TestNightStripAcrossTheFallBack(t *testing.T) {
	cfg := testCfg()
	cfg.MaintenanceWindow.Timezone = "America/New_York"
	cfg.MaintenanceWindow.Start = clock.HM{H: 23}
	cfg.MaintenanceWindow.End = clock.HM{H: 3}
	_, w := newApp(cfg)
	const mn = "2026-10-31"           // New York falls back at 02:00 on 2026-11-01
	now := at("2026-11-01T07:30:00Z") // 02:30 EST, inside the window
	segs := w.stripSegs(&Night{Issue: 1, Phase: "running"}, mn, now, 60)
	if segs == nil {
		t.Fatal("02:30 EST is inside a 23:00–03:00 window, but the strip says the window is over")
	}
	check(t, "the right edge reads 03:00", strings.Contains(segsText(segs), "03:00"))
}
