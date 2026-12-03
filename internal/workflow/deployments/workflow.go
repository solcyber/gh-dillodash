// Package deployments follows the newest deployment of chosen
// environments for as long as it is the newest, days if need be. Some
// deployments stay meaningful long after the run that created them ended:
// a review or distribution environment can sit in a waiting or processing
// state, and the dashboard follows a deploy only while its run is live,
// so such a deployment dropped out of view without a trace.
//
// The workflow adds a "deployments (N)" section with one row per followed
// environment: the newest deployment's state, its newest status
// description, the ref, and the status's age. A row is nobody's turn
// while it is fresh; once its newest status is stale_after_hours old it
// is flagged and is the viewer's to look at (o opens it on GitHub). Each
// environment costs two reads (the newest deployment, its newest status)
// every every_secs, never more often.
package deployments

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Name is the workflow's config table and state name.
const Name = "deployments"

// RowDeploy is the row kind of a followed environment.
const RowDeploy = "deployment"

// Item is one followed environment and what the last read found there:
// its newest deployment and that deployment's newest status (nil when
// there is none), or why it couldn't be read.
type Item struct {
	Repo   model.Repo
	Env    string
	Deploy *model.Deployment
	Status *model.DeploymentStatus
	// Err is the last read's failure; the deployment and status are the
	// last ones read before it (nil when never read).
	Err string
}

// Ident is (repo, a negative number from the environment's name): a
// followed environment has no number, and a negative one never meets a
// PR's or an issue's.
func (it *Item) Ident() model.Ident {
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(it.Env)))
	return model.Ident{Repo: it.Repo, Number: -1 - int(h.Sum32()&0x3fffffff)}
}

// At is when the deployment last said anything: its newest status, else
// the deployment itself (zero when there is none).
func (it *Item) At() time.Time {
	if it.Status != nil && !it.Status.CreatedAt.IsZero() {
		return it.Status.CreatedAt
	}
	if it.Deploy == nil {
		return time.Time{}
	}
	if !it.Deploy.UpdatedAt.IsZero() {
		return it.Deploy.UpdatedAt
	}
	return it.Deploy.CreatedAt
}

// State is the newest status's state ("success", "waiting", ...), "no
// status" for a deployment without one, "none" with no deployment.
func (it *Item) State() string {
	switch {
	case it.Deploy == nil:
		return "none"
	case it.Status == nil || it.Status.State == "":
		return "no status"
	}
	return strings.ToLower(it.Status.State)
}

// Stale reports a deployment that has not finished and whose newest
// word is older than after: one still queued, pending, in progress or
// waiting (or with no status at all). A deployment that ended (success,
// failure, error, inactive) is done, however long ago: a quiet
// environment is not a stalled one.
func (it *Item) Stale(now time.Time, after time.Duration) bool {
	at := it.At()
	return it.Deploy != nil && !at.IsZero() && now.Sub(at) > after && !Final(it.State())
}

// Final is a deployment status state that ends a deployment.
func Final(state string) bool {
	switch state {
	case "success", "failure", "error", "inactive":
		return true
	}
	return false
}

// Description is the newest status's description, else the deployment's.
func (it *Item) Description() string {
	if it.Status != nil && strings.TrimSpace(it.Status.Description) != "" {
		return strings.TrimSpace(it.Status.Description)
	}
	if it.Deploy != nil {
		return strings.TrimSpace(it.Deploy.Description)
	}
	return ""
}

// Ref is what was deployed: "main @3f888d2", as much as GitHub gave.
func (it *Item) Ref() string {
	if it.Deploy == nil {
		return ""
	}
	var parts []string
	if r := it.Deploy.Ref; r != "" && !strings.HasPrefix(it.Deploy.SHA, r) {
		parts = append(parts, r)
	}
	if sha := it.Deploy.SHA; sha != "" {
		parts = append(parts, "@"+sha[:min(7, len(sha))])
	}
	return strings.Join(parts, " ")
}

// where names the row: "web-portal release".
func (it *Item) where() string { return it.Repo.Name + " " + it.Env }

// State is one read's environments, in config order, and its warnings.
type State struct {
	Items    []*Item
	Warnings []string
}

// Workflow is the deployments workflow.
type Workflow struct {
	workflow.Base
	cfg *config.DeploymentsConfig

	mu     sync.Mutex
	last   *State
	readAt time.Time // when last was read (zero: never)
}

var _ workflow.Workflow = (*Workflow)(nil)

func init() {
	workflow.Register(Name, func(ctx *workflow.Context) (workflow.Workflow, error) {
		if ctx == nil || ctx.Config == nil || ctx.Config.Deployments == nil {
			return nil, nil
		}
		return New(ctx.Config.Deployments), nil
	})
}

// New builds the workflow from its config.
func New(cfg *config.DeploymentsConfig) *Workflow { return &Workflow{cfg: cfg} }

// Name is "deployments".
func (w *Workflow) Name() string { return Name }

// Order puts the section after the promote rows and before the window.
func (w *Workflow) Order() int { return 28 }

func (w *Workflow) every() time.Duration { return time.Duration(w.cfg.EverySecs) * time.Second }

func (w *Workflow) staleAfter() time.Duration {
	return time.Duration(w.cfg.StaleAfterHours) * time.Hour
}

// ---- refresh (worker goroutine) ----

// Refresh reads every followed environment's newest deployment and its
// newest status: two reads per environment, side by side, and only when
// every_secs has passed since the last read. Between reads it hands back
// the last state. A failed read keeps the environment's last deployment
// and says why; a rate limit returns the last state with the error.
func (w *Workflow) Refresh(ctx context.Context, gh ghapi.Client, _ []model.Repo, _ []*model.PR, _ []*model.Issue) (workflow.State, []string, error) {
	now := clock.Now()
	w.mu.Lock()
	last, readAt := w.last, w.readAt
	w.mu.Unlock()
	if last != nil && now.Sub(readAt) < w.every() {
		return last, last.Warnings, nil
	}
	prev := map[string]*Item{}
	if last != nil {
		for _, it := range last.Items {
			prev[key(it.Repo, it.Env)] = it
		}
	}
	var items []*Item
	for _, f := range w.cfg.Follow {
		for _, env := range f.Environments {
			items = append(items, &Item{Repo: f.Repo, Env: env})
		}
	}
	errs := make([]error, len(items))
	var wg sync.WaitGroup
	slots := make(chan struct{}, readsAtOnce)
	for i, it := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			defer workflow.Recover(&errs[i])
			errs[i] = read(ctx, gh, it)
		}()
	}
	wg.Wait()
	st := &State{Items: items}
	for i, it := range items {
		err := errs[i]
		if err == nil {
			continue
		}
		if ghapi.IsRateLimit(err) {
			if last != nil {
				return last, last.Warnings, err
			}
			return st, nil, err
		}
		if p := prev[key(it.Repo, it.Env)]; p != nil {
			it.Deploy, it.Status = p.Deploy, p.Status
		}
		it.Err = err.Error()
		st.Warnings = append(st.Warnings, fmt.Sprintf("deployments in %s (%s): %s%s", it.Repo, it.Env, err, tokenHint(err, it.Repo)))
	}
	w.mu.Lock()
	w.last, w.readAt = st, now
	w.mu.Unlock()
	return st, st.Warnings, nil
}

// readsAtOnce caps the environments read side by side, so a long follow
// list does not send every request at once (GitHub's secondary limit).
const readsAtOnce = 4

// read fills it with the environment's newest deployment and its newest
// status: one read each, the second only when there is a deployment. it
// changes only when both reads succeed, so a failed status read keeps the
// last deployment and status together.
func read(ctx context.Context, gh ghapi.Client, it *Item) error {
	deps, err := gh.Deployments(ctx, it.Repo, it.Env)
	if err != nil {
		return err
	}
	if len(deps) == 0 {
		return nil
	}
	d := deps[0]
	sts, err := gh.DeploymentStatuses(ctx, it.Repo, d.ID)
	if err != nil {
		return err
	}
	it.Deploy = &d
	if len(sts) > 0 {
		s := sts[0]
		it.Status = &s
	}
	return nil
}

func key(repo model.Repo, env string) string {
	return strings.ToLower(repo.String()) + "@" + strings.ToLower(env)
}

// tokenHint names the permission a 403 points at.
func tokenHint(err error, repo model.Repo) string {
	if e, ok := ghapi.AsError(err); (ok && e.Status == 403) || strings.Contains(err.Error(), "not accessible by personal access token") {
		return fmt.Sprintf(" — your token needs Deployments: Read on %s", repo.Name)
	}
	return ""
}

// Apply stores the state. A refresh that stopped at a rate limit before
// this workflow ran hands it nil: the last state stays.
func (w *Workflow) Apply(app workflow.App, s workflow.State) {
	if st, ok := s.(*State); ok && st != nil {
		app.SetState(Name, st)
	}
}

// ---- the list (UI goroutine) ----

func (w *Workflow) items(app workflow.App) []*Item {
	st, _ := app.State(Name).(*State)
	if st == nil {
		return nil
	}
	return st.Items
}

func searchParts(it *Item) []string {
	return []string{"deployment", it.Repo.String(), it.Env, it.State(), it.Description(), it.Ref()}
}

// SearchText is what the filter matches a row on.
func (w *Workflow) SearchText(row workflow.Row) string {
	if it, ok := row.Item.(*Item); ok && row.Kind == RowDeploy {
		return strings.Join(searchParts(it), " ")
	}
	return ""
}

// Sections is the "deployments (N)" section, in config order.
func (w *Workflow) Sections(app workflow.App, terms []string, _ string) []workflow.Row {
	var rows []workflow.Row
	for _, it := range w.items(app) {
		hay := strings.ToLower(strings.Join(searchParts(it), " "))
		ok := true
		for _, t := range terms {
			if !strings.Contains(hay, t) {
				ok = false
				break
			}
		}
		if ok {
			rows = append(rows, workflow.Row{Kind: RowDeploy, Item: it})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	head := workflow.Row{Kind: "header", Item: fmt.Sprintf("deployments (%d)", len(rows)), Meta: map[string]any{"icon": "release"}}
	return append([]workflow.Row{head}, rows...)
}

// Turn is the row's: the viewer's to look at once stale, else nobody's.
func (w *Workflow) Turn(now time.Time, it *Item) workflow.Turn {
	if !it.Stale(now, w.staleAfter()) {
		return workflow.Turn{}
	}
	t := workflow.You("o", "open the stale deployment", "deployment", workflow.PrioOwnFix)
	t.What, t.Since = it.where(), it.At().Add(w.staleAfter())
	return t
}

// URL is where o goes: the newest status's log or target link when it is
// on the GitHub host dillodash talks to (a run's log, say), else the
// environment's deployment history there. A status's links are whatever
// its creator wrote, so dillodash never opens one on another host by
// itself: Enter shows them instead.
func URL(app workflow.App, it *Item) string {
	host := ""
	if cfg := app.Config(); cfg != nil {
		host = cfg.GitHub.Host
	}
	if s := it.Status; s != nil {
		for _, u := range []string{s.LogURL, s.TargetURL} {
			if onHost(u, host) {
				return u
			}
		}
	}
	return ghapi.DeploymentsURL(host, it.Repo, it.Env)
}

// onHost reports an https URL whose host is the GitHub web host (no user
// part, no other port).
func onHost(raw, host string) bool {
	if host == "" {
		host = "github.com"
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && strings.EqualFold(u.Host, host)
}

// RowKinds renders the environment rows.
func (w *Workflow) RowKinds() map[string]workflow.RowKind {
	item := func(r workflow.Row) *Item { it, _ := r.Item.(*Item); return it }
	return map[string]workflow.RowKind{
		RowDeploy: {
			Icon:   "release",
			Browse: "deployment",
			Layout: w.layout,
			Author: func(r workflow.Row) string {
				if it := item(r); it != nil && it.Deploy != nil {
					return text.OrQ(it.Deploy.Creator.Login)
				}
				return ""
			},
			Segs: w.segs,
			URL: func(app workflow.App, r workflow.Row) string {
				if it := item(r); it != nil {
					return URL(app, it)
				}
				return ""
			},
			Open: func(app workflow.App, r workflow.Row) bool {
				it := item(r)
				if it == nil {
					return false
				}
				msg := it.where() + " is a deployment, not a PR — o opens " + URL(app, it)
				if s := it.Status; s != nil {
					for _, u := range []string{s.EnvironmentURL, s.TargetURL, s.LogURL} {
						if u != "" && u != URL(app, it) {
							msg += " — its link: " + u
							break
						}
					}
				}
				app.Notice(msg)
				return true
			},
			NumText: func(r workflow.Row) string {
				if it := item(r); it != nil {
					return text.Ellip(it.Env, 14)
				}
				return ""
			},
			Turn: func(app workflow.App, r workflow.Row) workflow.Turn {
				if it := item(r); it != nil {
					return w.Turn(app.Now(), it)
				}
				return workflow.Turn{}
			},
			Title: func(r workflow.Row) string {
				if it := item(r); it != nil {
					return it.Description()
				}
				return ""
			},
		},
	}
}

// chip is the row's state chip: "stale · 3d" (gold) once stale, else the
// newest status's state, colored by how it ended.
func (w *Workflow) chip(now time.Time, it *Item) []text.Seg {
	if it.Stale(now, w.staleAfter()) {
		age, _ := clock.ShortAge(it.At(), now)
		return scenes.Chip("stale · "+age, "chip.await")
	}
	st := it.State()
	switch st {
	case "success":
		return scenes.Chip(st, "chip.approved")
	case "failure", "error":
		return scenes.Chip(st, "chip.fail")
	case "inactive", "none", "no status":
		return scenes.Chip(st, "chip.draft")
	}
	return scenes.Chip(st, "chip.state") // queued, pending, in_progress, waiting
}

func (w *Workflow) layout(app workflow.App, items []workflow.Row, width, numW, repoW int) workflow.Layout {
	now := app.Now()
	chipW, refW, actorW := 0, 0, 0
	multi := false
	var first model.Repo
	for _, r := range items {
		it, ok := r.Item.(*Item)
		if !ok {
			continue
		}
		chipW = max(chipW, text.SegsWidth(w.chip(now, it)))
		refW = max(refW, text.Width(refText(it)))
		if it.Deploy != nil {
			actorW = max(actorW, text.Width(text.OrQ(it.Deploy.Creator.Login)))
		}
		if first.IsZero() {
			first = it.Repo
		} else if !strings.EqualFold(first.String(), it.Repo.String()) {
			multi = true
		}
	}
	cols := workflow.Layout{
		"chip":  min(24, chipW),
		"ref":   min(32, refW),
		"actor": workflow.AuthorW(app, min(14, actorW)),
		"age":   3,
	}
	if multi || app.MultiRepo() {
		cols["repo"] = min(workflow.RepoCap(width), max(repoW, text.Width(first.Name)))
		for _, r := range items {
			if it, ok := r.Item.(*Item); ok {
				cols["repo"] = min(workflow.RepoCap(width), max(cols["repo"], text.Width(it.Repo.Name)))
			}
		}
	}
	// narrow: the chip, what says stale, never goes
	fixed := func() int {
		n := 4 + numW + 1
		for _, v := range cols {
			n += v + 1
		}
		return n
	}
	for _, name := range []string{"age", "actor", "ref", "repo"} {
		if width-fixed() >= 24 {
			break
		}
		delete(cols, name)
	}
	cols["num"] = numW
	return cols
}

func refText(it *Item) string {
	if r := it.Ref(); r != "" {
		return glyphs.Ico("branch") + r
	}
	return ""
}

func (w *Workflow) segs(app workflow.App, row workflow.Row, L workflow.Layout, width, _ int) []text.Seg {
	it, ok := row.Item.(*Item)
	if !ok {
		return nil
	}
	now := app.Now()
	segs := []text.Seg{text.S(text.Pad(glyphs.G("release"), 1)+" ", "icon.queued")}
	segs = append(segs, text.S(workflow.NumCell(L, it.Repo.Name, it.Env)+" ", "num.issue"))
	if rw, ok := L["repo"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(it.Repo.Name, rw), rw)+" ", "stack"))
	}
	if cw, ok := L["chip"]; ok {
		segs = append(segs, text.MarkFirst(text.PadSegs(text.ClipSegs(w.chip(now, it), cw), cw), text.ColChip)...)
		segs = append(segs, text.S(" ", "text"))
	}
	if rw, ok := L["ref"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(refText(it), rw), rw)+" ", "muted"))
	}
	if aw, ok := L["actor"]; ok {
		a := ""
		if it.Deploy != nil {
			a = text.OrQ(it.Deploy.Creator.Login)
		}
		segs = append(segs, text.Mark(text.S(text.Pad(text.Ellip(a, aw), aw)+" ", "author"), text.ColWho))
	}
	if aw, ok := L["age"]; ok {
		age, st := clock.ShortAge(it.At(), now)
		segs = append(segs, text.S(text.Pad(age, aw)+" ", st))
	}
	title, tstyle := it.Description(), "title"
	switch {
	case it.Err != "":
		title, tstyle = "couldn't read: "+it.Err, "muted"
	case it.Deploy == nil:
		title, tstyle = "no deployment to "+it.Env+" yet", "muted"
	case it.Stale(now, w.staleAfter()):
		tstyle = "title.attn"
	}
	room := width - 3 - text.SegsWidth(segs)
	return append(segs, text.Mark(text.S(text.Ellip(title, room), tstyle), text.ColTitle))
}

// SummarySegs is "N stale deployments" in the header when any is stale;
// nothing otherwise (the section is quiet while everything is fresh).
func (w *Workflow) SummarySegs(app workflow.App) []text.Seg {
	now, n := app.Now(), 0
	for _, it := range w.items(app) {
		if it.Stale(now, w.staleAfter()) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	noun := "stale deployment"
	if n > 1 {
		noun += "s"
	}
	return []text.Seg{text.S(fmt.Sprintf("%s%d %s", glyphs.Ico("release"), n, noun), "sum.attn")}
}

// HelpRows are the workflow's help lines.
func (w *Workflow) HelpRows() [][2]string {
	return [][2]string{
		{"deploys", "o  on a followed environment: open its newest deployment (its log, else the environment's history)"},
	}
}

// LegendRows adds the deployment chips to the help legend.
func (w *Workflow) LegendRows() [][]text.Seg {
	row := []text.Seg{text.S(text.Pad("deploys", 10), "section")}
	row = append(row, scenes.Chip("waiting", "chip.state")...)
	row = append(row, text.S(" the newest status  ", "muted"))
	row = append(row, scenes.Chip("stale · 3d", "chip.await")...)
	row = append(row, text.S(fmt.Sprintf(" no word for over %dh: yours to look at (o)", w.cfg.StaleAfterHours), "muted"))
	return [][]text.Seg{row}
}
