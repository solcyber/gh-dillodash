package maintenancewindow

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Name is the workflow's config table name.
const Name = "maintenance_window"

// ReleaseState is the state name of the release workflow, whose state
// may implement workflow.QueuedProvider (queued releases carry the
// queued label but no queue marker of their own).
const ReleaseState = "release_pr"

// RowKind is the row kind of a queued PR.
const RowKind = "queued"

// Workflow is the maintenance-window workflow.
type Workflow struct {
	workflow.Base
	cfg  *config.MaintenanceWindowConfig
	ta   *config.TerraformApproveConfig
	bots config.BotsConfig // who besides the conductor bot may open a manifest issue
	// relQueued remembers, from the last Apply, whether the release
	// workflow had queued releases: the worker then fetches the
	// manifests even when no review PR is queued.
	relQueued atomic.Bool
	// comments are the queued PRs' comments as last read, each with the
	// PR's UpdatedAt then: a comment moves UpdatedAt, so while it holds
	// the comments are reused, not read again every refresh.
	commentsMu sync.Mutex
	comments   map[model.Ident]prComments
}

// prComments is one queued PR's comments, its UpdatedAt and when they
// were read.
type prComments struct {
	at   time.Time
	read time.Time
	cs   []model.Comment
}

// UpdatedAt has whole seconds, and the conductor labels a PR, then posts
// its marker a moment later: comments read within commentsSettle of the
// PR's UpdatedAt may predate a comment of that same second, so they are
// not kept. An edited or deleted comment does not move UpdatedAt: kept
// comments are read again after commentsMaxAge whatever.
const (
	commentsSettle = 30 * time.Second
	commentsMaxAge = 10 * time.Minute
)

// cachedComments is the PR's comments when they were read at its
// current UpdatedAt (a PR without one is always read).
func (w *Workflow) cachedComments(p *model.PR) ([]model.Comment, bool) {
	if p.UpdatedAt.IsZero() {
		return nil, false
	}
	w.commentsMu.Lock()
	defer w.commentsMu.Unlock()
	c, ok := w.comments[p.Ident()]
	if !ok || !c.at.Equal(p.UpdatedAt) || clock.Now().Sub(c.read) >= commentsMaxAge {
		return nil, false
	}
	return c.cs, true
}

// keepComments remembers what was read for the PRs queued now and
// forgets the PRs no longer queued.
func (w *Workflow) keepComments(queued []*model.PR, read map[model.Ident]prComments) {
	w.commentsMu.Lock()
	defer w.commentsMu.Unlock()
	if w.comments == nil {
		w.comments = map[model.Ident]prComments{}
	}
	live := make(map[model.Ident]bool, len(queued))
	for _, p := range queued {
		live[p.Ident()] = true
	}
	for id := range w.comments {
		if !live[id] {
			delete(w.comments, id)
		}
	}
	for id, c := range read {
		w.comments[id] = c
	}
}

// State is what a refresh computes: the open manifests by night, their
// issues (with comments) and the queued PRs' annotations. Nights is
// filled on Apply, where the viewer's login is known.
type State struct {
	Manifests map[string]*Manifest
	Nights    map[string]*Night
	Issues    []*model.Issue
	infos     map[model.Ident]*Info
}

func init() {
	workflow.Register(Name, func(ctx *workflow.Context) (workflow.Workflow, error) {
		if ctx.Config == nil || ctx.Config.MaintenanceWindow == nil {
			return nil, nil
		}
		return fromConfig(ctx.Config), nil
	})
}

// fromConfig builds the workflow from the whole config. With releases
// on, the manifests are read from the first refresh: AfterApply learns of
// queued or scheduled releases only after a pass, and a night's slots
// must not wait a whole refresh (or a restart) for it.
func fromConfig(c *config.Config) *Workflow {
	w := New(c.MaintenanceWindow, c.TerraformApprove)
	w.bots = c.Bots
	w.relQueued.Store(c.ReleasePR != nil)
	return w
}

// New builds the workflow; ta is the terraform workflow's config (its
// plan parser tells a queued plan's fate), the defaults when nil.
func New(cfg *config.MaintenanceWindowConfig, ta *config.TerraformApproveConfig) *Workflow {
	if ta == nil {
		ta = config.DefaultTerraformApprove()
	}
	return &Workflow{cfg: cfg, ta: ta}
}

// Name is "maintenance_window".
func (w *Workflow) Name() string { return Name }

// Order places the workflow after the terraform one.
func (w *Workflow) Order() int { return 30 }

// Config is the workflow's config.
func (w *Workflow) Config() *config.MaintenanceWindowConfig { return w.cfg }

// BotLogins names the conductor.
func (w *Workflow) BotLogins() []string { return []string{w.cfg.ConductorBot} }

// QueueNightPhrase is whose window a plain approve queues for right
// now ("tonight's" / "tomorrow night's"); other workflows find it on the
// window workflow through workflow.Context.Get(Name).
func (w *Workflow) QueueNightPhrase(now time.Time) string { return QueueNightPhrase(now, w.cfg) }

// InReleaseWindow reports whether now is inside the release span.
func (w *Workflow) InReleaseWindow(now time.Time) bool { return InReleaseWindow(now, w.cfg) }

// manifestRepo is where the manifests live: the config's, else the first
// review repo.
func (w *Workflow) manifestRepo(repos []model.Repo) model.Repo {
	if !w.cfg.ManifestRepo.IsZero() {
		return w.cfg.ManifestRepo
	}
	if len(repos) > 0 {
		return repos[0]
	}
	return model.Repo{}
}

// ---- refresh ----

// Refresh fetches the open manifests and each queued PR's comments, when
// some PR (or a queued release) carries the queued label. A queued PR's
// comments are read again only when its UpdatedAt moved. Best-effort: a
// failure leaves the queue section showing labels only.
func (w *Workflow) Refresh(ctx context.Context, gh ghapi.Client, repos []model.Repo, prs []*model.PR, issues []*model.Issue) (workflow.State, []string, error) {
	var queued []*model.PR
	for _, p := range prs {
		if HasQueuedLabel(p, w.cfg) {
			queued = append(queued, p)
		}
	}
	if len(queued) == 0 && !w.relQueued.Load() {
		w.keepComments(nil, nil)
		return &State{}, nil, nil
	}
	st := &State{Manifests: map[string]*Manifest{}, infos: map[model.Ident]*Info{}}
	var warns []string
	repo := w.manifestRepo(repos)
	if !repo.IsZero() {
		labelled, err := gh.IssuesWithLabel(ctx, repo, w.cfg.ManifestLabel, 10)
		if err != nil {
			warns = append(warns, "maintenance window: manifests not read: "+err.Error())
			if ghapi.IsRateLimit(err) {
				return nil, warns, err // nil: Apply keeps the last state
			}
		} else {
			// an issue someone else opened and labeled is not a manifest
			for _, i := range labelled {
				if i != nil && ManifestAuthor(i.Author.Login, w.cfg, w.bots) {
					st.Issues = append(st.Issues, i)
					if n, read := i.Comments.TotalCount, len(i.Comments.Nodes); n > read {
						// attendance and who posted what come from these
						// comments: an early one unread can refuse a command
						warns = append(warns, fmt.Sprintf("maintenance window: %s#%d has %d comments and only the last %d were read — an early /attend or command may not count", i.Repo.Name, i.Number, n, read))
					}
				}
			}
			st.Manifests = ParseManifests(st.Issues, w.cfg)
		}
	}
	// the queued PRs' comments side by side, read in list order; a PR
	// not updated since its comments were read reuses them
	comments := make([][]model.Comment, len(queued))
	errs := make([]error, len(queued))
	fresh := make([]bool, len(queued))
	var wg sync.WaitGroup
	for i, p := range queued {
		if cs, ok := w.cachedComments(p); ok {
			comments[i] = cs
			continue
		}
		fresh[i] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer workflow.Recover(&errs[i])
			comments[i], errs[i] = gh.PRComments(ctx, p.Repo, p.Number)
		}()
	}
	wg.Wait()
	read := map[model.Ident]prComments{}
	for i, p := range queued {
		now := clock.Now()
		if fresh[i] && errs[i] == nil && !p.UpdatedAt.IsZero() && now.Sub(p.UpdatedAt) >= commentsSettle {
			read[p.Ident()] = prComments{at: p.UpdatedAt, read: now, cs: comments[i]}
		}
	}
	w.keepComments(queued, read)
	for i, p := range queued {
		if err := errs[i]; err != nil {
			if ghapi.IsRateLimit(err) {
				return st, warns, err // the manifests and what was read stand
			}
			warns = append(warns, fmt.Sprintf("maintenance window: %s#%d comments not read: %s", p.Repo.Name, p.Number, err))
			continue
		}
		marker := ParseMarker(comments[i], w.cfg)
		fate := QueuedPlanState(marker, comments[i], p, w.ta)
		st.infos[p.Ident()] = &Info{Marker: marker, Stack: LatestPlanStack(comments[i], marker),
			Stale: fate != FateQueued, Reapprove: fate == FateReplanned}
	}
	return st, warns, nil
}

// Annotate attaches each queued PR's Info (pr.Get("window")).
func (w *Workflow) Annotate(prs []*model.PR, issues []*model.Issue, s workflow.State) {
	st, _ := s.(*State)
	if st == nil {
		return
	}
	for _, p := range prs {
		if info, ok := st.infos[p.Ident()]; ok {
			p.Set(Ext, info)
		}
	}
}

// Apply stores the state and reads the nights' attendance for the viewer.
// A nil state (a refresh that stopped, at a rate limit or a cancel,
// before this workflow finished) keeps the last one as it is: blanking it
// would drop the manifests, the nights and the window rows until the
// next clean refresh, maybe in the window itself. It is not recomputed:
// that would write a State an action may be reading, and drop the marks
// of commands just posted (markMine), which stop W posting them twice.
func (w *Workflow) Apply(app workflow.App, s workflow.State) {
	st, _ := s.(*State)
	if st == nil {
		if old, _ := app.State(Name).(*State); old != nil {
			return
		}
		st = &State{}
	}
	if st.Manifests == nil {
		st.Manifests = map[string]*Manifest{}
	}
	st.Nights = WindowNights(st.Issues, app.Me(), w.cfg)
	app.SetState(Name, st)
}

// AfterApply notes whether the release workflow holds queued or
// scheduled releases: the manifests are read while it does.
func (w *Workflow) AfterApply(app workflow.App) {
	scheduled := 0
	if sp, ok := app.State(ReleaseState).(workflow.ScheduledProvider); ok && sp != nil {
		scheduled = len(sp.ScheduledForWindow())
	}
	want := len(w.queuedReleases(app)) > 0 || scheduled > 0
	if want && !w.relQueued.Swap(want) {
		// A release joined the queue during this pass: the manifests
		// were skipped, so fetch them now rather than at the next tick.
		app.RefreshSoon(2 * time.Second)
		return
	}
	w.relQueued.Store(want)
}

// markMine records the viewer's posted command on night without writing
// the State the UI is drawing: a copy with the new night goes back
// through SetState, which takes the app's lock.
func (w *Workflow) markMine(app workflow.App, night, cmd string) {
	old := w.state(app)
	n, ok := old.Nights[night]
	if !ok || n == nil {
		return
	}
	nn := *n
	nn.Mine.set(cmd, StatePosted)
	st := *old
	st.Nights = make(map[string]*Night, len(old.Nights))
	for k, v := range old.Nights {
		st.Nights[k] = v
	}
	st.Nights[night] = &nn
	app.SetState(Name, &st)
}

func (w *Workflow) state(app workflow.App) *State {
	st, _ := app.State(Name).(*State)
	if st == nil {
		return &State{Manifests: map[string]*Manifest{}, Nights: map[string]*Night{}}
	}
	return st
}

// queuedReleases are the release workflow's PRs queued for the window:
// one carrying the queued label must still be queued (its plan alive);
// one the release workflow queues by its approving review (the
// conductor labels nothing before the freeze) is taken at its word.
func (w *Workflow) queuedReleases(app workflow.App) []*model.PR {
	qp, ok := app.State(ReleaseState).(workflow.QueuedProvider)
	if !ok || qp == nil {
		return nil
	}
	var out []*model.PR
	for _, p := range qp.QueuedForWindow() {
		if !HasQueuedLabel(p, w.cfg) || IsQueued(p, w.cfg) {
			out = append(out, p)
		}
	}
	return out
}

// queuedRelease is the release workflow's queued release with pr's
// identity, or nil. A release queued by its approval carries no queued
// label (the conductor labels it scheduled at the freeze), so IsQueued
// alone never finds it.
func (w *Workflow) queuedRelease(app workflow.App, pr *model.PR) *model.PR {
	for _, p := range w.queuedReleases(app) {
		if p.Ident() == pr.Ident() {
			return p
		}
	}
	return nil
}

// isRelease reports a PR of another repo than the manifest's: a release
// item (rel:<repo>#<n>), not a terraform one.
func (w *Workflow) isRelease(pr *model.PR) bool { return prRef(pr, w.cfg).repo != "" }

// check is CommandCheck plus the release rule: a release joins the
// manifest only at the freeze, and the conductor refuses a cancel for a
// rel: id the manifest does not list.
func (w *Workflow) check(cmd string, info *Night, night, me string, now time.Time, item *Item, pr *model.PR) (bool, string) {
	if cmd == CmdCancel && pr != nil && item == nil && w.isRelease(pr) {
		return false, w.releaseNotListed(pr, night, now)
	}
	return CommandCheck(cmd, info, night, me, now, item, w.cfg)
}

// releaseNotListed says why a release cannot be canceled on the
// night's manifest, and what takes it out instead.
func (w *Workflow) releaseNotListed(pr *model.PR, night string, now time.Time) string {
	id := fmt.Sprintf("rel:%s#%d", pr.Repo.Name, pr.Number)
	if cutoff, err := WallToUTC(night, w.cfg.Cutoff, w.cfg); err == nil && now.Before(cutoff) {
		return fmt.Sprintf("%s joins the manifest at the %s freeze; until then a Request changes review takes it out", id, w.cfg.Local().T(w.cfg.Cutoff))
	}
	return fmt.Sprintf("%s is not an item of the night's manifest", id)
}

// ---- classification ----

// trustedManifest reports a manifest issue the conductor (or a [bots]
// login) opened: the screen draws the same manifests W posts to. A
// stranger's labeled issue stays in the issues list.
func (w *Workflow) trustedManifest(i *model.Issue) bool {
	return i != nil && ManifestIssueNight(i, w.cfg) != "" && ManifestAuthor(i.Author.Login, w.cfg, w.bots)
}

// Claims takes queued PRs and manifest issues out of the core sections.
func (w *Workflow) Claims(row workflow.Row) bool {
	switch v := row.Item.(type) {
	case *model.PR:
		return row.Kind == "pr" && IsQueued(v, w.cfg)
	case *model.Issue:
		return row.Kind == "issue" && w.trustedManifest(v)
	}
	return false
}

// SearchText is the stack of a queued row.
func (w *Workflow) SearchText(row workflow.Row) string {
	if pr, ok := row.Item.(*model.PR); ok {
		if info := InfoOf(pr); info != nil {
			return info.Stack
		}
	}
	return ""
}

// matches: every term appears in the PR's number, title, author, labels,
// repo or stack (case-insensitive).
func (w *Workflow) matches(pr *model.PR, terms []string) bool {
	parts := []string{fmt.Sprintf("#%d", pr.Number), pr.Title, pr.Author.Login,
		strings.Join(pr.Labels.Names(), " "), pr.Repo.Name}
	if info := InfoOf(pr); info != nil {
		parts = append(parts, info.Stack)
	}
	return termsIn(terms, parts)
}

func (w *Workflow) matchesIssue(i *model.Issue, terms []string) bool {
	return termsIn(terms, []string{fmt.Sprintf("#%d", i.Number), i.Title, i.Author.Login,
		strings.Join(i.Labels.Names(), " "), i.Repo.Name})
}

func termsIn(terms, parts []string) bool {
	hay := strings.ToLower(strings.Join(parts, " "))
	for _, t := range terms {
		if !strings.Contains(hay, strings.ToLower(t)) {
			return false
		}
	}
	return true
}

// ---- list ----

// Sections is the queued-for-the-window section: the review repos'
// queued PRs and the release workflow's queued releases under their
// nights, each night's manifest issue first.
func (w *Workflow) Sections(app workflow.App, terms []string, me string) []workflow.Row {
	st := w.state(app)
	var queued []*model.PR
	for _, p := range app.AllPRs() {
		if IsQueued(p, w.cfg) && w.matches(p, terms) {
			queued = append(queued, p)
		}
	}
	var rels []*model.PR
	for _, p := range w.queuedReleases(app) {
		if w.matches(p, terms) {
			rels = append(rels, p)
		}
	}
	var manifests []*model.Issue
	for _, i := range app.Issues() {
		if w.trustedManifest(i) {
			manifests = append(manifests, i)
		}
	}
	rows := QueueRows(queued, rels, st.Manifests, app.Now(), manifests,
		func(i *model.Issue) bool { return w.matchesIssue(i, terms) }, w.cfg)
	// a night's manifest row draws the night's timeline in its title's
	// place, read at draw time so the now mark moves
	for i, r := range rows {
		night, _ := r.Meta[workflow.NightRow].(string)
		if r.Kind != "issue" || night == "" {
			continue
		}
		rows[i].Meta[workflow.TitleSegs] = func(room int) []text.Seg {
			return w.stripSegs(w.state(app).Nights[night], night, app.Now(), room)
		}
	}
	return rows
}

// revText is a queued row's revertibility column.
func revText(pr *model.PR) string {
	info := InfoOf(pr)
	if info == nil || info.Marker == nil || info.Marker.Revertible == nil {
		return ""
	}
	if *info.Marker.Revertible {
		return glyphs.Ico("rev") + "revertible"
	}
	return glyphs.Ico("attend") + "attended night needed"
}

func statusOf(pr *model.PR) string {
	if info := InfoOf(pr); info != nil && info.Status != "" {
		return text.Ellip(info.Status, 30)
	}
	return "queued"
}

func stackOf(pr *model.PR) string {
	if info := InfoOf(pr); info != nil && info.Stack != "" {
		return info.Stack
	}
	return "?"
}

// RowKinds defines the "queued" row: chip, stack, revertibility, title.
func (w *Workflow) RowKinds() map[string]workflow.RowKind {
	return map[string]workflow.RowKind{RowKind: {
		Icon: "queued",
		Layout: func(app workflow.App, items []workflow.Row, width, numW, repoW int) workflow.Layout {
			chipW, stackW, revW := 0, 0, 0
			for _, r := range items {
				pr := r.Item.(*model.PR)
				chipW = max(chipW, text.Width(statusOf(pr)))
				stackW = max(stackW, text.Width(stackOf(pr)))
				revW = max(revW, text.Width(revText(pr)))
			}
			cols := workflow.Layout{"chip": chipW + 2, "stack": min(34, stackW), "rev": revW}
			return workflow.FitColumns(cols, width, numW, workflow.MinTitle, "rev", "stack")
		},
		Segs: func(app workflow.App, row workflow.Row, L workflow.Layout, width, pos int) []text.Seg {
			pr := row.Item.(*model.PR)
			status := statusOf(pr)
			// gold: rolled, or held until an attendee posts the release
			cstyle := "chip.queued"
			switch {
			case strings.HasPrefix(status, "scheduled"):
				cstyle = "chip.sched"
			case strings.HasPrefix(status, "rolled"), strings.HasPrefix(status, "awaiting "+w.cfg.ReleaseCommand):
				cstyle = "chip.rolled"
			}
			var segs []text.Seg
			if g := glyphs.G("queued"); g != "" {
				segs = append(segs, text.S(g+" ", "icon.queued"))
			}
			segs = append(segs, text.S(text.Pad(model.Ref(pr.Repo, pr.Number, app.MultiRepo()), L["num"])+" ", "num"))
			segs = append(segs, text.MarkFirst(text.PadSegs(scenes.Chip(status, cstyle), L["chip"]), text.ColChip)...)
			segs = append(segs, text.S(" ", "text"))
			if sw, ok := L["stack"]; ok {
				segs = append(segs, text.S(text.Pad(text.Ellip(stackOf(pr), sw), sw)+" ", "stack"))
			}
			if rw, ok := L["rev"]; ok {
				style := "rev.ok"
				if info := InfoOf(pr); info != nil && info.Marker != nil && info.Marker.Revertible != nil && !*info.Marker.Revertible {
					style = "rev.attend"
				}
				segs = append(segs, text.S(text.Pad(revText(pr), rw)+" ", style))
			}
			room := width - 3 - text.SegsWidth(segs)
			return append(segs, text.Mark(text.S(text.Ellip(pr.Title, room), "title"), text.ColTitle))
		},
		Title: func(row workflow.Row) string {
			if pr, ok := row.Item.(*model.PR); ok {
				return pr.Title
			}
			return ""
		},
	}}
}

// HeaderExtra gives a night sub-header its countdown to the window's
// start and the attendance: who attends, who checked in, and gold when
// someone has to act for a not-revertible item.
func (w *Workflow) HeaderExtra(app workflow.App, row workflow.Row, width int) ([]text.Seg, []text.Seg) {
	night, _ := row.Meta[workflow.NightRow].(string)
	if row.Kind != "header" || night == "" {
		return nil, nil
	}
	now := app.Now()
	var extra []text.Seg
	if cd := Countdown(night, now, w.cfg); cd != "" {
		// blue while it is far, gold in the last quarter hour
		style := "sum.info"
		if start, err := WallToUTC(night, w.cfg.Start, w.cfg); err == nil && start.Sub(now) <= soonBefore {
			style = "sum.attn"
		}
		extra = []text.Seg{text.S("  "+glyphs.G("sep")+" ", "faint"), text.S(cd, style)}
	} else if info := w.state(app).Nights[night]; info != nil && info.Live() && InReleaseWindow(now, w.cfg) {
		extra = []text.Seg{text.S("  "+glyphs.G("sep")+" ", "faint"), text.S("live now", "sum.attn")}
	}
	return extra, w.NightSegs(app, night, now)
}

// soonBefore is when a night's countdown turns gold.
const soonBefore = 15 * time.Minute

// NightSegs is what a night sub-header adds after its label.
func (w *Workflow) NightSegs(app workflow.App, night string, now time.Time) []text.Seg {
	info := w.state(app).Nights[night]
	if info == nil {
		return nil
	}
	local := w.cfg.Local()
	needs := false
	for _, it := range info.Items {
		if it.Revertible != nil && !*it.Revertible && (it.Flag == "scheduled" || it.Flag == "attended-only") {
			needs = true
		}
	}
	if !needs {
		for _, p := range app.AllPRs() {
			i := InfoOf(p)
			if i != nil && i.Night == night && IsQueued(p, w.cfg) && i.Marker != nil && i.Marker.Revertible != nil && !*i.Marker.Revertible {
				needs = true
				break
			}
		}
	}
	start, until := ReleaseSpan(info, night, w.cfg)
	// the manifest's number goes last: a narrow header drops whole
	// fields from the end, and what to do outranks where it is posted
	issue := text.S(fmt.Sprintf("  #%d", info.Issue), "faint")
	var segs []text.Seg
	if MissedFreeze(info, night, now, w.cfg) {
		// the action first: nothing runs tonight
		segs = append(segs, text.S("  ", "text"))
		segs = append(segs, scenes.Chip(glyphs.G("warn")+" missed freeze", "chip.act")...)
		return append(segs, text.S("  "+w.cfg.MissedHint(), "sum.attn"), issue)
	}
	if c := Closing(info, night, now, w.cfg); c != "" {
		segs = append(segs, text.S("  "+c, "sum.info"))
	}
	live := info.Live()
	switch {
	case len(info.CheckedIn) > 0:
		var who []string
		for _, c := range info.CheckedIn {
			who = append(who, "@"+c.Login)
		}
		segs = append(segs, text.S("  checked in: "+strings.Join(who, ", "), "sum.info"))
	case len(info.Attendees) > 0:
		if needs && live && !now.Before(start) {
			// the action first: a narrow screen clips from the right
			s := "  " + w.cfg.ReleaseCommand + " now (W)"
			if !until.IsZero() {
				s += " by " + local.TAt(until)
			}
			segs = append(segs, text.S(s, "sum.attn"))
		}
		segs = append(segs, text.S("  attending: "+mentions(info.Attendees), "sum.info"))
	case needs && live:
		cutoff, _ := WallToUTC(night, w.cfg.Cutoff, w.cfg)
		day, attended := nightDay(night, w.cfg)
		switch {
		case !attended && now.Before(cutoff):
			// not a night anyone is expected to attend: said calmly; W still
			// posts the command (one approval covers the night)
			segs = append(segs, text.S("  not an attended night (W attends tonight anyway)", "sum.info"))
		case !attended:
			segs = append(segs, text.S(fmt.Sprintf("  not an attended night: held items roll to %s", shortDay(w.cfg.NextAttended(day))), "sum.info"))
		case now.Before(cutoff):
			segs = append(segs, text.S(fmt.Sprintf("  needs %s (W) by %s", w.cfg.AttendCommand, local.T(w.cfg.Cutoff)), "sum.attn"))
		default:
			segs = append(segs, text.S("  nobody attending: not-revertible items roll", "sum.attn"))
		}
	}
	return append(segs, issue)
}

// nightDay is the weekday of a night ("2026-10-21") and whether it is an
// attended one ([workflows.maintenance_window] attended_days). A night
// that does not parse counts as attended, so nothing is ever hidden by
// a bad date.
func nightDay(night string, cfg *config.MaintenanceWindowConfig) (time.Weekday, bool) {
	t, err := time.Parse("2006-01-02", night)
	if err != nil {
		return 0, true
	}
	return t.Weekday(), cfg.Attended(t.Weekday())
}

// shortDay is "Thu".
func shortDay(d time.Weekday) string { return d.String()[:3] }

// SummarySegs is the "N queued tonight" chip, left out at 0 like every
// count of nothing (a release already in the lane or on its way has left
// the night's list, and "0 queued tonight" beside its "queued in lane"
// read as a contradiction).
func (w *Workflow) SummarySegs(app workflow.App) []text.Seg {
	today := fmtNight(w.cfg.Local().Today(app.Now()))
	tonight, in := 0, false
	for _, r := range app.Rows() {
		if r.Kind == "header" {
			n, _ := r.Meta[workflow.NightRow].(string)
			in = n == today
		} else if in && (r.Kind == RowKind || r.Kind == "release") {
			tonight++
		}
	}
	if tonight == 0 {
		return nil
	}
	return []text.Seg{text.S(fmt.Sprintf("%s%d queued tonight", glyphs.Ico("window"), tonight), "sum.info")}
}

// ---- the w key ----

// Keys binds W in the list, a PR's detail and an issue's detail (the
// manifest's own: an issue opens in the "issue" view).
func (w *Workflow) Keys() []workflow.Key {
	return []workflow.Key{
		{View: "list", Ch: keymap.S(keymap.Window), Label: "window", Priority: 50, Handler: w.DoWindow, Offer: w.offerWindow},
		{View: "detail", Ch: keymap.S(keymap.Window), Label: "window", Priority: 50, Handler: w.DoWindow, Offer: w.offerWindow},
		{View: "issue", Ch: keymap.S(keymap.Window), Label: "window", Priority: 50, Handler: w.DoWindow, Offer: w.offerWindow},
	}
}

// Target is (night, queued PR or nil) for the w key: the selected or
// open PR's night when it is queued for a window, a manifest row's
// night, else the next night that has a manifest issue.
func (w *Workflow) Target(app workflow.App) (string, *model.PR) {
	st := w.state(app)
	var pr *model.PR
	night := ""
	if app.CurrentView() == "list" {
		if row, ok := app.Selected(); ok {
			switch v := row.Item.(type) {
			case *model.PR:
				if row.Kind == RowKind || (row.Kind == "release" && (IsQueued(v, w.cfg) || w.queuedRelease(app, v) != nil)) {
					pr = v
				}
			case *model.Issue:
				night, _ = row.Meta[workflow.NightRow].(string)
			}
		}
	} else {
		switch d := app.Detail().(type) {
		case *model.PR:
			for _, p := range app.AllPRs() {
				if p.Ident() == d.Ident() && IsQueued(p, w.cfg) {
					pr = p
					break
				}
			}
			if pr == nil {
				pr = w.queuedRelease(app, d)
			}
		case *model.Issue:
			for n, info := range st.Nights {
				if info.Issue == d.Number {
					night = n
					break
				}
			}
		}
	}
	if night == "" && pr != nil {
		if info := InfoOf(pr); info != nil {
			night = info.Night
		}
	}
	if night == "" {
		today := fmtNight(w.cfg.Local().Today(app.Now()))
		var ahead []string
		for n := range st.Nights {
			if n >= today {
				ahead = append(ahead, n)
			}
		}
		sort.Strings(ahead)
		if len(ahead) > 0 {
			night = ahead[0]
		}
	}
	return night, pr
}

// CancelText is the cancel command for a PR: "#N" for a PR of the
// manifest repo; for a release of another repo the manifest's own
// rel:<repo>#<pr> id when it is well formed and names that release
// (workflow.CancelID), else one built from the PR.
func (w *Workflow) CancelText(pr *model.PR, item *Item) string {
	if r := prRef(pr, w.cfg); r.repo != "" {
		iid := ""
		if item != nil {
			iid = item.ID
		}
		return w.cfg.CancelCommand + " " + workflow.CancelID(iid, r.repo, pr.Number)
	}
	return fmt.Sprintf("%s #%d", w.cfg.CancelCommand, pr.Number)
}

// DoWindow is the w key: attend, release or cancel on the night's
// manifest issue, or open it. Each command is checked against the
// conductor's rules first, confirmed, then posted as a plain comment
// for the conductor to judge.
func (w *Workflow) DoWindow(app workflow.App) {
	if !workflow.StaleGate(app, "window") {
		return
	}
	st := w.state(app)
	night, pr := w.Target(app)
	var info *Night
	if night != "" {
		info = st.Nights[night]
	}
	if info == nil {
		switch {
		case night == "":
			app.Notice("nothing is queued for a maintenance window")
		case pr != nil && w.isRelease(pr):
			app.Notice(fmt.Sprintf("no manifest issue for the night of %s yet: %s", night, w.releaseNotListed(pr, night, app.Now())))
		default:
			app.Notice(fmt.Sprintf("no manifest issue for the night of %s yet (r refreshes)", night))
		}
		return
	}
	me := app.Me()
	now := app.Now()
	local := w.cfg.Local()
	var item *Item
	if pr != nil {
		want := prRef(pr, w.cfg)
		for k := range info.Items {
			if itemRef(info.Items[k]) == want {
				item = &info.Items[k]
				break
			}
		}
	}
	type cmd struct{ name, text string }
	cmds := []cmd{{CmdAttend, w.cfg.AttendCommand}, {CmdRelease, w.cfg.ReleaseCommand}}
	if pr != nil {
		cmds = append(cmds, cmd{CmdCancel, w.CancelText(pr, item)})
	}
	var labels []string
	for _, c := range cmds {
		ok, why := w.check(c.name, info, night, me, now, item, pr)
		t := c.text
		if !ok {
			t += " (not now)"
		}
		labels = append(labels, fmt.Sprintf("%-22s %s", t, why))
	}
	// open manifest #N, unless it is what is open already
	onManifest := false
	if is, ok := app.Detail().(*model.Issue); ok && is != nil && app.CurrentView() != "list" && is.Number == info.Issue {
		onManifest = is.Repo.IsZero() || is.Repo == w.manifestRepo(app.Repos())
	}
	if !onManifest {
		labels = append(labels, fmt.Sprintf("open manifest #%d", info.Issue))
	}
	title := fmt.Sprintf("window %s %s, manifest #%d: %s", night, local.T(w.cfg.Start), info.Issue, AttendanceText(info, w.cfg))
	if w.cfg.Team != "" {
		title += fmt.Sprintf(" (commands count only from @%s)", w.cfg.Team)
	}
	i := app.Pick(title, labels)
	if i < 0 || i >= len(labels) {
		app.Notice("window: nothing posted")
		return
	}
	repo := w.manifestRepo(app.Repos())
	if i == len(cmds) {
		app.OpenDetail(repo, info.Issue, "issue", nil)
		return
	}
	c := cmds[i]
	// the clock moved while the menu was up: check again
	if ok, why := w.check(c.name, info, night, me, app.Now(), item, pr); !ok {
		app.Notice(fmt.Sprintf("%s not posted: %s", c.text, why))
		return
	}
	if !workflow.PostGuard(app, c.text) {
		return
	}
	if !app.Confirm(fmt.Sprintf("post %s on manifest #%d (window %s %s)?", c.text, info.Issue, night, local.T(w.cfg.Start))) {
		app.Notice(c.text + " not posted")
		return
	}
	// and again while the confirm was up: one left open past the cutoff
	// must not post a command the conductor no longer counts
	if ok, why := w.check(c.name, info, night, me, app.Now(), item, pr); !ok {
		app.Notice(fmt.Sprintf("%s not posted: %s", c.text, why))
		return
	}
	if _, unsure, err := workflow.Post(app, repo, info.Issue, c.text); err != nil {
		workflow.PostFailed(app, "", c.text, unsure, err)
		return
	}
	if c.name != CmdCancel {
		w.markMine(app, night, c.name)
	}
	app.OK(fmt.Sprintf("posted %s on #%d; the conductor replies there within a minute", c.text, info.Issue))
	if c.name == CmdRelease {
		app.Launch()
	} else {
		app.Celebrate(false)
	}
	app.Refresh(true)
	// the conductor's reply lands ~30-60 s later: fetch it then, not at
	// the next refresh tick
	app.RefreshSoon(45 * time.Second)
}

// ---- help, legend ----

// HelpRows describes the W key.
func (w *Workflow) HelpRows() [][2]string {
	return [][2]string{{"window", fmt.Sprintf("W  %s, %s or %s on the night's manifest (list or a PR)",
		w.cfg.AttendCommand, w.cfg.ReleaseCommand, w.cfg.CancelCommand)}}
}

// LegendRows shows the window chips.
func (w *Workflow) LegendRows() [][]text.Seg {
	sp := text.S("  ", "text")
	row := []text.Seg{text.S(text.Pad("window", 10), "section")}
	row = append(row, scenes.Chip("queued", "chip.queued")...)
	row = append(row, sp)
	row = append(row, scenes.Chip("scheduled "+w.cfg.Local().T(w.cfg.Start), "chip.sched")...)
	row = append(row, sp)
	row = append(row, scenes.Chip("rolled", "chip.rolled")...)
	row = append(row, sp, text.S(glyphs.Ico("rev")+"revertible", "rev.ok"), sp,
		text.S(glyphs.Ico("attend")+"attended night needed", "rev.attend"))
	return [][]text.Seg{row, w.stripLegend()}
}

// offerWindow: W is offered where the window's commands are the next
// step: on a row of the window's section (a queued PR, a night's
// manifest), on a release or PR queued for a night, and on any row
// while the release window is open. A night needs a manifest to post on.
func (w *Workflow) offerWindow(f workflow.Focus) (string, bool) {
	if f.State == nil {
		return "", false
	}
	st, _ := f.State(Name).(*State)
	if st == nil || len(st.Nights) == 0 {
		return "", false
	}
	label := "window: /attend, /release"
	if InReleaseWindow(f.Now, w.cfg) {
		return label, true
	}
	if f.View == "list" && f.HasRow {
		if f.Row.Kind == RowKind {
			return label, true
		}
		if _, ok := f.Row.Meta[workflow.NightRow].(string); ok {
			return label, true
		}
	}
	if pr, ok := f.Item().(*model.PR); ok && pr != nil && IsQueued(pr, w.cfg) {
		return label, true
	}
	// a night's manifest itself, open in its detail
	if is, ok := f.Item().(*model.Issue); ok && is != nil && f.View != "list" {
		for _, info := range st.Nights {
			if info != nil && info.Issue == is.Number && is.Repo == w.cfg.ManifestRepo {
				return label, true
			}
		}
	}
	return "", false
}
