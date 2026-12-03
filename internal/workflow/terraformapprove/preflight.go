package terraformapprove

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Preflight states: what the preflight workflow says of one head.
const (
	PreflightPassed  = "passed"
	PreflightRunning = "running"
	PreflightFailed  = "failed"
	PreflightMissing = "missing" // no run on the head that did something
)

// Chip labels a terraform row wears while preflight is not green on its
// head: the validator refuses an approve until it is.
const (
	PreflightRunningLabel = "preflight running"
	PreflightFailedLabel  = "preflight failed"
)

// ExtPreflight is the Ext key the preflight verdict of the PR's head is
// stored under (Preflight): by the refresh on a list row, by
// EnrichDetail on the detail.
const ExtPreflight = "terraform_preflight"

// Preflight is the preflight workflow's verdict on one head.
type Preflight struct {
	SHA   string
	State string
}

// preflightState is the verdict of one workflow's runs on one head: any
// success passes (the validator takes any successful run); otherwise the
// newest attempt decides, a canceled or skipped run giving way to an
// older one that did something. No run that did something is "missing".
func preflightState(runs []model.WorkflowRun) string {
	for _, r := range runs {
		if r.Status == "completed" && r.Conclusion == "success" {
			return PreflightPassed
		}
	}
	runs = append([]model.WorkflowRun(nil), runs...)
	sort.SliceStable(runs, func(i, j int) bool { return attemptAt(runs[i]).After(attemptAt(runs[j])) })
	for _, r := range runs {
		if r.Status != "completed" {
			return PreflightRunning
		}
		switch r.Conclusion {
		case "cancelled", "skipped":
			continue
		}
		return PreflightFailed
	}
	return PreflightMissing
}

// attemptAt is when a run's latest attempt started: a re-run of an
// older run is newer than a run created after its first attempt.
func attemptAt(r model.WorkflowRun) time.Time {
	if r.RunStartedAt.After(r.CreatedAt) {
		return r.RunStartedAt
	}
	return r.CreatedAt
}

// isWorkflow reports whether run r is of the workflow file name.
func isWorkflow(r model.WorkflowRun, file string) bool {
	return r.Path == file || strings.HasSuffix(r.Path, "/workflows/"+file)
}

// preflightFromHeadRuns is the verdict from every run on sha (the head's
// runs, as WorkflowRuns lists them): no preflight run there is missing.
func preflightFromHeadRuns(runs []model.WorkflowRun, file, sha string) Preflight {
	var mine []model.WorkflowRun
	for _, r := range runs {
		if isWorkflow(r, file) && (r.HeadSHA == "" || r.HeadSHA == sha) {
			mine = append(mine, r)
		}
	}
	return Preflight{SHA: sha, State: preflightState(mine)}
}

// PreflightOf is the preflight verdict stored for pr's current head: the
// detail's own first, then the list row's; false when neither knows it
// for this head.
func PreflightOf(pr, listed *model.PR) (Preflight, bool) {
	if pr == nil {
		return Preflight{}, false
	}
	for _, p := range []*model.PR{pr, listed} {
		if p == nil {
			continue
		}
		if v, ok := p.Get(ExtPreflight).(Preflight); ok && v.SHA != "" && v.SHA == pr.HeadRefOid {
			return v, true
		}
	}
	return Preflight{}, false
}

// preflightRefresh is the refresh's state: the verdict of each listed
// head the preflight workflow's newest runs name, by repo and head.
type preflightRefresh struct {
	byHead map[string]Preflight // "owner/name@sha"
}

func headKey(repo model.Repo, sha string) string { return repo.String() + "@" + sha }

// covers reports whether the workflow reads repo.
func (w *Workflow) covers(repo model.Repo) bool {
	if len(w.cfg.Repos) == 0 {
		return true
	}
	for _, r := range w.cfg.Repos {
		if r == repo {
			return true
		}
	}
	return false
}

// pfCache is what the session knows of preflight beyond one refresh: a
// head that passed (a success is permanent), a repo without the
// workflow (its listing answered 404), the repos the last refresh read
// (need) and this refresh's early reads of them (early).
type pfCache struct {
	mu         sync.Mutex
	passed     map[string]bool // headKey
	noWorkflow map[model.Repo]bool
	need       []model.Repo
	early      *pfEarly
}

// pfEarly is one refresh's preflight reads sent beside the list
// (Prefetch). planned is fixed when it starts; runs, a repo read without
// an error, is complete once done is closed.
type pfEarly struct {
	planned map[model.Repo]bool
	done    chan struct{}
	runs    map[model.Repo][]model.WorkflowRun
}

// takeEarly hands Refresh the early reads once.
func (c *pfCache) takeEarly() *pfEarly {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.early
	c.early = nil
	return e
}

func (c *pfCache) setNeed(repos []model.Repo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.need = repos
}

func (c *pfCache) isPassed(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.passed[key]
}

func (c *pfCache) notePassed(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.passed == nil {
		c.passed = map[string]bool{}
	}
	c.passed[key] = true
}

func (c *pfCache) missing(repo model.Repo) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noWorkflow[repo]
}

func (c *pfCache) noteMissing(repo model.Repo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.noWorkflow == nil {
		c.noWorkflow = map[model.Repo]bool{}
	}
	c.noWorkflow[repo] = true
}

// Prefetch sends, beside the list reads, the preflight reads the last
// refresh made (its repos with a head that had not passed), so a steady
// refresh does not wait for the list before sending them. Refresh uses
// them and reads only the repos they leave out. The first refresh knows
// no heads yet and prefetches nothing.
func (w *Workflow) Prefetch(ctx context.Context, gh ghapi.Client, _ []model.Repo) {
	file := w.cfg.PreflightWorkflow
	if file == "" || gh == nil {
		return
	}
	e := &pfEarly{planned: map[model.Repo]bool{}, done: make(chan struct{}), runs: map[model.Repo][]model.WorkflowRun{}}
	w.pf.mu.Lock()
	need := append([]model.Repo(nil), w.pf.need...)
	for _, repo := range need {
		if !w.pf.noWorkflow[repo] {
			e.planned[repo] = true
		}
	}
	w.pf.early = e // replaces any a refresh that never reached Refresh left
	w.pf.mu.Unlock()
	go func() {
		defer close(e.done)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for repo := range e.planned {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var err error
				defer workflow.Recover(&err)
				var runs []model.WorkflowRun
				runs, err = gh.WorkflowHeadRuns(ctx, repo, file, "", 1)
				if err == nil {
					mu.Lock()
					e.runs[repo] = runs
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}()
}

// Refresh reads, when preflight_workflow is set, the preflight
// workflow's newest runs once per repo with an open PR (the repos side
// by side), so a row shows a red or running preflight without its
// detail. A repo is not read when every listed head there already
// passed this session, nor once it answered that it has no such
// workflow. A head those runs do not name stays unknown (A reads it
// before posting). A repo Prefetch read beside the list is not read
// again (one that failed there is). Advisory: a read that fails is a
// warning; only a rate limit is returned.
func (w *Workflow) Refresh(ctx context.Context, gh ghapi.Client, _ []model.Repo, prs []*model.PR, _ []*model.Issue) (workflow.State, []string, error) {
	file := w.cfg.PreflightWorkflow
	early := w.pf.takeEarly()
	if file == "" || gh == nil {
		return nil, nil, nil
	}
	heads := map[model.Repo]map[string]bool{}
	var repos []model.Repo
	st := &preflightRefresh{byHead: map[string]Preflight{}}
	for _, pr := range prs {
		if pr == nil || pr.HeadRefOid == "" || (pr.State != "" && pr.State != "OPEN") || !w.covers(pr.Repo) {
			continue
		}
		if heads[pr.Repo] == nil {
			heads[pr.Repo] = map[string]bool{}
			repos = append(repos, pr.Repo)
		}
		heads[pr.Repo][pr.HeadRefOid] = true
		if key := headKey(pr.Repo, pr.HeadRefOid); w.pf.isPassed(key) {
			st.byHead[key] = Preflight{SHA: pr.HeadRefOid, State: PreflightPassed}
		}
	}
	var toRead []model.Repo
	for _, repo := range repos {
		if w.pf.missing(repo) {
			continue
		}
		for sha := range heads[repo] {
			if !w.pf.isPassed(headKey(repo, sha)) {
				toRead = append(toRead, repo)
				break
			}
		}
	}
	w.pf.setNeed(toRead)
	runsOf := make([][]model.WorkflowRun, len(toRead))
	errs := make([]error, len(toRead))
	var wg sync.WaitGroup
	read := func(i int, repo model.Repo) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer workflow.Recover(&errs[i])
			runsOf[i], errs[i] = gh.WorkflowHeadRuns(ctx, repo, file, "", 1)
		}()
	}
	// the repos the early reads left out go now; then the early reads
	// stand in for theirs, and one that failed is read again
	for i, repo := range toRead {
		if early == nil || !early.planned[repo] {
			read(i, repo)
		}
	}
	if early != nil {
		<-early.done
		for i, repo := range toRead {
			if !early.planned[repo] {
				continue
			}
			if runs, ok := early.runs[repo]; ok {
				runsOf[i] = runs
			} else {
				read(i, repo)
			}
		}
	}
	wg.Wait()
	var warns []string
	var limit error
	for i, repo := range toRead {
		if err := errs[i]; err != nil {
			if ghapi.IsRateLimit(err) {
				if limit == nil {
					limit = err
				}
				continue
			}
			if e, ok := ghapi.AsError(err); ok && e.Status == 404 {
				w.pf.noteMissing(repo) // no such workflow here: its rows stay unknown
				continue
			}
			warns = append(warns, fmt.Sprintf("preflight runs of %s: %v", repo, err))
			continue
		}
		bySHA := map[string][]model.WorkflowRun{}
		for _, r := range runsOf[i] {
			if heads[repo][r.HeadSHA] {
				bySHA[r.HeadSHA] = append(bySHA[r.HeadSHA], r)
			}
		}
		for sha, rs := range bySHA {
			v := Preflight{SHA: sha, State: preflightState(rs)}
			if v.State == PreflightPassed {
				w.pf.notePassed(headKey(repo, sha))
			}
			st.byHead[headKey(repo, sha)] = v
		}
	}
	return st, warns, limit
}

// Annotate puts each listed head's preflight verdict on its row.
func (w *Workflow) Annotate(prs []*model.PR, _ []*model.Issue, s workflow.State) {
	st, ok := s.(*preflightRefresh)
	if !ok || st == nil {
		return
	}
	for _, pr := range prs {
		if pr == nil {
			continue
		}
		if v, ok := st.byHead[headKey(pr.Repo, pr.HeadRefOid)]; ok {
			pr.Set(ExtPreflight, v)
		}
	}
}

// preflightRefusal is why the validator would refuse an approve on pr
// right now because of preflight, "" when preflight passed on its head
// (or no preflight_workflow is set). A verdict short of passed is read
// again (one read of the head's runs): it may have finished since, and
// an unknown one is never guessed.
func (w *Workflow) preflightRefusal(app workflow.App, pr, listed *model.PR) string {
	file := w.cfg.PreflightWorkflow
	if file == "" {
		return ""
	}
	sha := model.ShortSHA(pr.HeadRefOid)
	cmd := w.cfg.ApproveCommand
	p, ok := PreflightOf(pr, listed)
	if !ok || p.State != PreflightPassed {
		app.Flash(fmt.Sprintf("reading %s on %s...", file, sha))
		runs, err := readHeadPreflight(app.Context(), app.GH(), pr.Repo, file, pr.HeadRefOid)
		if err != nil {
			return fmt.Sprintf("couldn't read preflight on %s (%s) — the validator refuses %s until it passes; press r and retry", sha, err, cmd)
		}
		p = preflightFromHeadRuns(runs, file, pr.HeadRefOid)
		if p.State == PreflightPassed {
			w.pf.notePassed(headKey(pr.Repo, pr.HeadRefOid))
		}
	}
	if p.State == PreflightPassed {
		return ""
	}
	return w.preflightWords(p.State, sha)
}

// headRunsPages is how many pages of the workflow's newest runs A reads
// when its head index has nothing for the head yet.
const headRunsPages = 2

// readHeadPreflight is the preflight workflow's runs on sha, as the
// validator finds them: the workflow's head index first, then, when that
// has nothing (it lags a run that just finished), the workflow's newest
// runs (headRunsPages pages of 100) narrowed to the head.
func readHeadPreflight(ctx context.Context, gh ghapi.Client, repo model.Repo, file, sha string) ([]model.WorkflowRun, error) {
	runs, err := gh.WorkflowHeadRuns(ctx, repo, file, sha, 1)
	if err != nil || len(runs) > 0 {
		return runs, err
	}
	for page := 1; page <= headRunsPages; page++ {
		rs, err := gh.WorkflowHeadRuns(ctx, repo, file, "", page)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.HeadSHA == sha {
				runs = append(runs, r)
			}
		}
		if len(rs) < 100 {
			break
		}
	}
	return runs, nil
}

// conflictRefusal is why the validator refuses an approve on a PR that
// conflicts with its base (refuse_conflicting), "" otherwise. GitHub's
// UNKNOWN (still computing) is never a conflict.
func (w *Workflow) conflictRefusal(pr *model.PR) string {
	if !w.cfg.RefuseConflicting || !strings.EqualFold(pr.Mergeable, "CONFLICTING") {
		return ""
	}
	return fmt.Sprintf("conflicts with %s — rebase first; the validator refuses it", baseOr(pr.BaseRefName))
}

// preflightWords is what a verdict says on the plans card and in A's
// refusal.
func (w *Workflow) preflightWords(state, sha string) string {
	cmd := w.cfg.ApproveCommand
	switch state {
	case PreflightPassed:
		return fmt.Sprintf("preflight passed on %s", sha)
	case PreflightRunning:
		return fmt.Sprintf("preflight is still running on %s — the validator refuses %s until it passes", sha, cmd)
	case PreflightFailed:
		return fmt.Sprintf("preflight failed on %s — fix and push", sha)
	}
	return fmt.Sprintf("preflight has not run on %s — the validator refuses %s until it passes; push or re-run it", sha, cmd)
}

// gateLines are the plans card's lines for what the validator checks
// beside the plan: a conflict with the base (refuse_conflicting) and
// preflight on the head (preflight_workflow).
func (w *Workflow) gateLines(pr, listed *model.PR, width, inner int) []text.Line {
	var out []text.Line
	warn := func(s string) {
		out = append(out, scenes.CardLines([]text.Seg{text.S(glyphs.Ico("warn"), "toast.warn"), text.S(s, "toast.warn")}, width, inner)...)
	}
	if why := w.conflictRefusal(pr); why != "" {
		warn(why)
	}
	if w.cfg.PreflightWorkflow == "" {
		return out
	}
	sha := model.ShortSHA(pr.HeadRefOid)
	p, ok := PreflightOf(pr, listed)
	switch {
	case !ok:
		out = append(out, scenes.CardLines([]text.Seg{text.S(glyphs.Ico("info"), "muted"),
			text.S(fmt.Sprintf("preflight on %s not read yet: A reads it before posting", sha), "muted")}, width, inner)...)
	case p.State == PreflightPassed:
		out = append(out, scenes.CardLines([]text.Seg{text.S(glyphs.Ico("info"), "muted"),
			text.S(w.preflightWords(p.State, sha), "muted")}, width, inner)...)
	default:
		warn(w.preflightWords(p.State, sha))
	}
	return out
}
