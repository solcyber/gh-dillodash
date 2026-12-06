// Package failedruns keeps the failed runs of chosen Actions workflows on
// the dashboard for as long as the branch each one ran for exists. Some
// work reaches its base branch through a workflow rather than a pull
// request (a lander that checks a pushed branch and moves it on, then
// deletes it): when such a run fails there is no PR to show the failure,
// and nothing on the dashboard said so.
//
// The workflow adds a "failed runs (N)" section with one row per branch
// whose newest run of the followed workflow failed, while that branch
// still exists. A row is the viewer's turn (o opens the run). Deleting the
// branch, or a newer run on it that did not fail, clears the row at the
// next read, so a branch that lives on (main) shows only its newest
// run's failure. Each follow entry costs two reads every every_secs: the
// workflow's runs since lookback_hours ago (only the branch's own runs
// when the glob names one branch), and the branches under the glob's
// fixed prefix.
package failedruns

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/url"
	"path"
	"sort"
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
const Name = "failed_runs"

// RowFailed is the row kind of a branch whose newest run failed.
const RowFailed = "failed_run"

// pageSize is how many runs one read returns (ghapi.WorkflowHeadRuns),
// and maxPages how many pages a refresh reads at most: the next page only
// while the last one ended inside the lookback.
const (
	pageSize = 100
	maxPages = 3
)

// Item is one branch whose newest run of a followed workflow failed.
type Item struct {
	Repo     model.Repo
	Workflow string // the workflow file
	Branch   string
	Run      model.WorkflowRun
}

// Ident is (repo, a negative number from the workflow and branch): a
// branch has no number, and a negative one never meets a PR's or an
// issue's.
func (it *Item) Ident() model.Ident {
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(it.Workflow) + "@" + it.Branch))
	return model.Ident{Repo: it.Repo, Number: -1 - int(h.Sum32()&0x3fffffff)}
}

// At is when the run ended (its last update), else when it was created.
func (it *Item) At() time.Time {
	if !it.Run.UpdatedAt.IsZero() {
		return it.Run.UpdatedAt
	}
	return it.Run.CreatedAt
}

// Conclusion is how the run ended, for the chip: "failure", "timed out",
// "startup failure".
func (it *Item) Conclusion() string {
	return strings.ReplaceAll(strings.ToLower(it.Run.Conclusion), "_", " ")
}

// WorkflowName is the run's workflow name, else the file.
func (it *Item) WorkflowName() string {
	if n := strings.TrimSpace(it.Run.Name); n != "" {
		return n
	}
	return it.Workflow
}

// Title is the run's title as the Actions page shows it.
func (it *Item) Title() string {
	if t := strings.TrimSpace(it.Run.DisplayTitle); t != "" {
		return t
	}
	return it.WorkflowName() + " failed on " + it.Branch
}

// Num is the run's number in its workflow ("#88"), what the Actions
// page shows; "run" when GitHub gave none.
func (it *Item) Num() string {
	if it.Run.RunNumber > 0 {
		return fmt.Sprintf("#%d", it.Run.RunNumber)
	}
	return "run"
}

// NumCol is the run's number column: "run 412", never "#412", which
// reads as an issue or a pull request ("infra#412" is one) and is no
// number : goes to. Messages keep GitHub's own "deploy #412" (Num).
func (it *Item) NumCol() string {
	if it.Run.RunNumber > 0 {
		return workflow.RunNum(it.Run.RunNumber)
	}
	return "run"
}

// branchText is the branch column: the branch glyph and the name.
func (it *Item) branchText() string { return glyphs.Ico("branch") + it.Branch }

// where names the row: "infra fix/a".
func (it *Item) where() string { return it.Repo.Name + " " + it.Branch }

// Failed is a conclusion that means the run failed and someone must look:
// not a success, a skip, a cancel or a neutral end.
func Failed(conclusion string) bool {
	switch strings.ToLower(conclusion) {
	case "failure", "timed_out", "startup_failure":
		return true
	}
	return false
}

// State is one read's rows, in config order and newest first within an
// entry, and its warnings.
type State struct {
	Items    []*Item
	Warnings []string
}

// Workflow is the failed-runs workflow.
type Workflow struct {
	workflow.Base
	cfg *config.FailedRunsConfig

	mu     sync.Mutex
	last   *State
	readAt time.Time // when last was read (zero: never)
}

var _ workflow.Workflow = (*Workflow)(nil)

func init() {
	workflow.Register(Name, func(ctx *workflow.Context) (workflow.Workflow, error) {
		if ctx == nil || ctx.Config == nil || ctx.Config.FailedRuns == nil {
			return nil, nil
		}
		return New(ctx.Config.FailedRuns), nil
	})
}

// New builds the workflow from its config.
func New(cfg *config.FailedRunsConfig) *Workflow { return &Workflow{cfg: cfg} }

// Name is "failed_runs".
func (w *Workflow) Name() string { return Name }

// Order puts the section after the deployments and before the window.
func (w *Workflow) Order() int { return 29 }

func (w *Workflow) every() time.Duration { return time.Duration(w.cfg.EverySecs) * time.Second }

// ---- refresh (worker goroutine) ----

// GlobPrefix is the fixed part of a glob before its first metacharacter:
// the prefix the branches are read under ("fix/*" -> "fix/").
func GlobPrefix(glob string) string {
	if i := strings.IndexAny(glob, `*?[\`); i >= 0 {
		return glob[:i]
	}
	return glob
}

// Exact reports a glob with no metacharacter: one branch ("main").
func Exact(glob string) bool { return glob != "" && GlobPrefix(glob) == glob }

// RunBranch is the branch a run belongs to under glob: its own branch
// when that matches, else, for a run started by a dispatch (which runs on
// the default branch and names the branch it acts on in its run-name),
// the first word of its title that does. A push or pull request run's
// title is a commit headline, which may mention any branch, so it is
// never read. "" when nothing matches.
func RunBranch(r model.WorkflowRun, glob string) string {
	if ok, _ := path.Match(glob, r.HeadBranch); ok && r.HeadBranch != "" {
		return r.HeadBranch
	}
	if r.Event != "repository_dispatch" && r.Event != "workflow_dispatch" {
		return ""
	}
	for _, f := range strings.Fields(r.DisplayTitle) {
		f = strings.Trim(f, "`'\"()[]{}<>,;:.")
		if f == "" {
			continue
		}
		if ok, _ := path.Match(glob, f); ok {
			return f
		}
	}
	return ""
}

// Pick turns one entry's runs (newest first, as read) and the branches
// that exist into rows: per branch the newest run, a row when it has
// completed and failed and the branch still exists. A newer run in
// progress hides an older failure (someone is on it). A pull request
// run from a fork is not the branch's: a fork's branch may share its
// name ("main").
func Pick(f config.FailedRunsFollow, runs []model.WorkflowRun, branches []string) []*Item {
	exists := make(map[string]bool, len(branches))
	for _, b := range branches {
		exists[b] = true
	}
	runs = append([]model.WorkflowRun(nil), runs...)
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].CreatedAt.After(runs[j].CreatedAt) })
	seen := map[string]bool{}
	var out []*Item
	for _, r := range runs {
		if fromFork(r, f.Repo) {
			continue
		}
		b := RunBranch(r, f.BranchGlob)
		if b == "" || seen[b] {
			continue
		}
		seen[b] = true
		if !exists[b] || !strings.EqualFold(r.Status, "completed") || !Failed(r.Conclusion) {
			continue
		}
		out = append(out, &Item{Repo: f.Repo, Workflow: f.Workflow, Branch: b, Run: r})
	}
	return out
}

// fromFork reports a pull request run whose head came from another repo.
func fromFork(r model.WorkflowRun, repo model.Repo) bool {
	switch r.Event {
	case "pull_request", "pull_request_target":
	default:
		return false
	}
	h := r.HeadRepository.FullName
	return h != "" && !strings.EqualFold(h, repo.String())
}

// Refresh reads every follow entry's runs and branches, side by side, and
// only when every_secs has passed since the last read. Between reads it
// hands back the last state. An entry whose read fails keeps its last
// rows and says why; a rate limit returns the last state with the error.
func (w *Workflow) Refresh(ctx context.Context, gh ghapi.Client, _ []model.Repo, _ []*model.PR, _ []*model.Issue) (workflow.State, []string, error) {
	now := clock.Now()
	w.mu.Lock()
	last, readAt := w.last, w.readAt
	w.mu.Unlock()
	if last != nil && now.Sub(readAt) < w.every() {
		return last, last.Warnings, nil
	}
	// the branch reads, one per (repo, prefix) however many entries share it
	type refKey struct {
		repo   string
		prefix string
	}
	var keys []refKey
	keyRepo := map[refKey]model.Repo{}
	for _, f := range w.cfg.Follow {
		k := refKey{strings.ToLower(f.Repo.String()), GlobPrefix(f.BranchGlob)}
		if _, ok := keyRepo[k]; !ok {
			keys = append(keys, k)
			keyRepo[k] = f.Repo
		}
	}
	type entry struct {
		runs []model.WorkflowRun
		full bool // maxPages pages read, all inside the lookback
		err  error
	}
	entries := make([]entry, len(w.cfg.Follow))
	type branchRead struct {
		names []string
		err   error
	}
	branchReads := make([]branchRead, len(keys))
	var wg sync.WaitGroup
	slots := make(chan struct{}, readsAtOnce)
	for i, f := range w.cfg.Follow {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			defer workflow.Recover(&entries[i].err)
			since := now.Add(-time.Duration(f.LookbackHours) * time.Hour)
			entries[i].runs, entries[i].full, entries[i].err = readRuns(ctx, gh, f, since)
		}()
	}
	for i, k := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			defer workflow.Recover(&branchReads[i].err)
			branchReads[i].names, branchReads[i].err = gh.BranchRefs(ctx, keyRepo[k], k.prefix)
		}()
	}
	wg.Wait()
	refs := make(map[refKey][]string, len(keys))
	refErr := make(map[refKey]error, len(keys))
	for i, k := range keys {
		refs[k], refErr[k] = branchReads[i].names, branchReads[i].err
	}

	prev := map[string][]*Item{}
	if last != nil {
		for _, it := range last.Items {
			k := followKey(it.Repo, it.Workflow)
			prev[k] = append(prev[k], it)
		}
	}
	st := &State{}
	shown := map[model.Ident]bool{} // overlapping entries list a branch once
	add := func(it *Item) {
		if !shown[it.Ident()] {
			shown[it.Ident()] = true
			st.Items = append(st.Items, it)
		}
	}
	for i, f := range w.cfg.Follow {
		err := entries[i].err
		rk := refKey{strings.ToLower(f.Repo.String()), GlobPrefix(f.BranchGlob)}
		if err == nil {
			err = refErr[rk]
		}
		if err != nil {
			if ghapi.IsRateLimit(err) {
				if last != nil {
					return last, last.Warnings, err
				}
				return st, nil, err
			}
			for _, it := range prev[followKey(f.Repo, f.Workflow)] {
				if ok, _ := path.Match(f.BranchGlob, it.Branch); ok {
					add(it)
				}
			}
			st.Warnings = append(st.Warnings, fmt.Sprintf("failed runs of %s in %s: %s%s", f.Workflow, f.Repo, err, tokenHint(err, f.Repo)))
			continue
		}
		if entries[i].full {
			st.Warnings = append(st.Warnings, fmt.Sprintf("failed runs of %s in %s: over %d runs in the last %dh, only the newest %d read (lower lookback_hours)",
				f.Workflow, f.Repo, pageSize*maxPages, f.LookbackHours, pageSize*maxPages))
		}
		for _, it := range Pick(f, entries[i].runs, refs[rk]) {
			add(it)
		}
	}
	w.mu.Lock()
	w.last, w.readAt = st, now
	w.mu.Unlock()
	return st, st.Warnings, nil
}

// readRuns is the workflow's runs created at or after since, newest
// first: one page of 100, and the next (up to maxPages) only while the
// page just read ended inside the lookback. full reports that the last
// page read still did. A glob that names one branch reads that branch's
// runs only, one page: its newest run is all Pick looks at, and a busy
// workflow's other branches (pull requests) never push it out of reach.
func readRuns(ctx context.Context, gh ghapi.Client, f config.FailedRunsFollow, since time.Time) (runs []model.WorkflowRun, full bool, err error) {
	if Exact(f.BranchGlob) {
		got, err := gh.WorkflowBranchRuns(ctx, f.Repo, f.Workflow, f.BranchGlob, 1)
		if err != nil {
			return nil, false, err
		}
		for _, r := range got {
			if !r.CreatedAt.Before(since) {
				runs = append(runs, r)
			}
		}
		return runs, false, nil
	}
	for page := 1; page <= maxPages; page++ {
		got, err := gh.WorkflowHeadRuns(ctx, f.Repo, f.Workflow, "", page)
		if err != nil {
			return nil, false, err
		}
		for _, r := range got {
			if !r.CreatedAt.Before(since) {
				runs = append(runs, r)
			}
		}
		if len(got) < pageSize || got[len(got)-1].CreatedAt.Before(since) {
			return runs, false, nil
		}
	}
	return runs, true, nil
}

// readsAtOnce caps the reads sent side by side (GitHub's secondary limit).
const readsAtOnce = 4

func followKey(repo model.Repo, file string) string {
	return strings.ToLower(repo.String()) + ":" + strings.ToLower(file)
}

// tokenHint names the permission a 403 points at.
func tokenHint(err error, repo model.Repo) string {
	if e, ok := ghapi.AsError(err); (ok && e.Status == 403) || strings.Contains(err.Error(), "not accessible by personal access token") {
		return fmt.Sprintf(" — your token needs Actions: Read and Contents: Read on %s", repo.Name)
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
	return []string{"failed", "run", it.Repo.String(), it.Workflow, it.WorkflowName(), it.Branch, it.Conclusion(), it.Title(), it.Run.Actor.Login}
}

// SearchText is what the filter matches a row on.
func (w *Workflow) SearchText(row workflow.Row) string {
	if it, ok := row.Item.(*Item); ok && row.Kind == RowFailed {
		return strings.Join(searchParts(it), " ")
	}
	return ""
}

// Sections is the "failed runs (N)" section.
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
			rows = append(rows, workflow.Row{Kind: RowFailed, Item: it})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	head := workflow.Row{Kind: "header", Item: fmt.Sprintf("failed runs (%d)", len(rows)), Meta: map[string]any{"icon": "fail"}}
	return append([]workflow.Row{head}, rows...)
}

// Turn is the viewer's: a failed run on a live branch is there to fix.
func (w *Workflow) Turn(it *Item) workflow.Turn {
	t := workflow.You("o", "open the failed run", "failed run", workflow.PrioOwnFix)
	t.What, t.Since = it.where(), it.At()
	return t
}

// URL is where o goes: the run's page when GitHub's link is on the host
// dillodash talks to, else built from its id.
func URL(app workflow.App, it *Item) string {
	host := ""
	if cfg := app.Config(); cfg != nil {
		host = cfg.GitHub.Host
	}
	if onHost(it.Run.HTMLURL, host) {
		return it.Run.HTMLURL
	}
	return ghapi.RunURL(host, it.Repo, it.Run.ID)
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

// RowKinds renders the failed-run rows.
func (w *Workflow) RowKinds() map[string]workflow.RowKind {
	item := func(r workflow.Row) *Item { it, _ := r.Item.(*Item); return it }
	return map[string]workflow.RowKind{
		RowFailed: {
			Icon:   "fail",
			Browse: "run", // Enter opens it on GitHub, as o does
			Layout: w.layout,
			Author: func(r workflow.Row) string {
				if it := item(r); it != nil {
					return text.OrQ(it.Run.Actor.Login)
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
			NumText: func(r workflow.Row) string {
				if it := item(r); it != nil {
					return it.NumCol()
				}
				return "run"
			},
			Turn: func(_ workflow.App, r workflow.Row) workflow.Turn {
				if it := item(r); it != nil {
					return w.Turn(it)
				}
				return workflow.Turn{}
			},
			Title: func(r workflow.Row) string {
				if it := item(r); it != nil {
					return it.Title()
				}
				return ""
			},
		},
	}
}

func chip(it *Item) []text.Seg { return scenes.Chip(it.Conclusion(), "chip.fail") }

func (w *Workflow) layout(app workflow.App, items []workflow.Row, width, numW, repoW int) workflow.Layout {
	chipW, brW, wfW, actorW := 0, 0, 0, 0
	multi := false
	var first model.Repo
	for _, r := range items {
		it, ok := r.Item.(*Item)
		if !ok {
			continue
		}
		chipW = max(chipW, text.SegsWidth(chip(it)))
		brW = max(brW, text.Width(it.branchText()))
		wfW = max(wfW, text.Width(it.WorkflowName()))
		actorW = max(actorW, text.Width(text.OrQ(it.Run.Actor.Login)))
		if first.IsZero() {
			first = it.Repo
		} else if !strings.EqualFold(first.String(), it.Repo.String()) {
			multi = true
		}
	}
	cols := workflow.Layout{
		"chip":     min(20, chipW),
		"branch":   min(32, brW),
		"workflow": min(20, wfW),
		"actor":    workflow.AuthorW(app, min(14, actorW)),
		"age":      3,
	}
	if multi || app.MultiRepo() {
		cols["repo"] = min(workflow.RepoCap(width), max(repoW, text.Width(first.Name)))
		for _, r := range items {
			if it, ok := r.Item.(*Item); ok {
				cols["repo"] = min(workflow.RepoCap(width), max(cols["repo"], text.Width(it.Repo.Name)))
			}
		}
	}
	// narrow: the chip, what says it failed, never goes; the branch goes
	// last (the title usually names it too)
	fixed := func() int {
		n := 4 + numW + 1
		for _, v := range cols {
			n += v + 1
		}
		return n
	}
	for _, name := range []string{"age", "actor", "workflow", "repo", "branch"} {
		if width-fixed() >= 24 {
			break
		}
		delete(cols, name)
	}
	cols["num"] = numW
	return cols
}

func (w *Workflow) segs(app workflow.App, row workflow.Row, L workflow.Layout, width, _ int) []text.Seg {
	it, ok := row.Item.(*Item)
	if !ok {
		return nil
	}
	now := app.Now()
	segs := []text.Seg{text.S(text.Pad(glyphs.G("fail"), 1)+" ", "ci.fail")}
	segs = append(segs, text.S(workflow.NumCell(L, it.Repo, it.NumCol())+" ", "num.issue"))
	if rw, ok := L["repo"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(it.Repo.Name, rw), rw)+" ", "stack"))
	}
	if cw, ok := L["chip"]; ok {
		segs = append(segs, text.MarkFirst(text.PadSegs(text.ClipSegs(chip(it), cw), cw), text.ColChip)...)
		segs = append(segs, text.S(" ", "text"))
	}
	if bw, ok := L["branch"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(it.branchText(), bw), bw)+" ", "muted"))
	}
	if ww, ok := L["workflow"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(it.WorkflowName(), ww), ww)+" ", "muted"))
	}
	if aw, ok := L["actor"]; ok {
		segs = append(segs, text.Mark(text.S(text.Pad(text.Ellip(text.OrQ(it.Run.Actor.Login), aw), aw)+" ", "author"), text.ColWho))
	}
	if aw, ok := L["age"]; ok {
		age, st := clock.ShortAge(it.At(), now)
		segs = append(segs, text.S(text.Pad(age, aw)+" ", st))
	}
	room := width - 3 - text.SegsWidth(segs)
	return append(segs, text.Mark(text.S(text.Ellip(it.Title(), room), "title.attn"), text.ColTitle))
}

// SummarySegs is "N failed runs" in the header while any row is shown.
func (w *Workflow) SummarySegs(app workflow.App) []text.Seg {
	n := len(w.items(app))
	if n == 0 {
		return nil
	}
	noun := "failed run"
	if n > 1 {
		noun += "s"
	}
	return []text.Seg{text.S(fmt.Sprintf("%s%d %s", glyphs.Ico("fail"), n, noun), "sum.attn")}
}

// HelpRows are the workflow's help lines.
func (w *Workflow) HelpRows() [][2]string {
	return [][2]string{
		{"failed", "o  on a failed run: open it on GitHub (the row stays while its branch exists and no newer run on it passed)"},
	}
}

// LegendRows adds the failed-run chip to the help legend.
func (w *Workflow) LegendRows() [][]text.Seg {
	row := []text.Seg{text.S(text.Pad("failed", 10), "section")}
	row = append(row, scenes.Chip("failure", "chip.fail")...)
	row = append(row, text.S(" the newest run on a live branch failed: yours to look at (o)", "muted"))
	return [][]text.Seg{row}
}
