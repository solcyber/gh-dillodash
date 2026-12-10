package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/clock/clocktest"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	_ "github.com/solcyber/gh-dillodash/internal/workflow/all"
	"github.com/solcyber/gh-dillodash/internal/workflow/promote"
	"github.com/solcyber/gh-dillodash/internal/workflow/releasepr"
)

// The refresh budget: one org-shaped config (two review repos, eight
// requested repos and their organization, four promote repos, release
// PRs and waiting runs found by discovery) on the fake, and what one
// refresh asks GitHub for, read by read. The first load and a steady
// refresh (refresh_secs later, nothing changed) are pinned separately:
// a change that adds a read shows here as a changed number.

// budgetRepos are the fixture's repos by role.
var (
	budgetReview    = []string{"infra", "web-portal"}
	budgetRequested = []string{"api", "billing", "search", "mobile", "docs", "auth", "ledger", "notify"}
	budgetPromote   = []string{"api", "billing", "search", "mobile"}
	budgetRelease   = []string{"api", "billing", "ledger", "search"}
	budgetWaiting   = []string{"infra", "api", "billing"}
)

func acmeRepo(name string) model.Repo { return model.Repo{Owner: "acme", Name: name} }

func acmeRepos(names []string) []model.Repo {
	out := make([]model.Repo, len(names))
	for i, n := range names {
		out[i] = acmeRepo(n)
	}
	return out
}

func quoted(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = `"acme/` + n + `"`
	}
	return strings.Join(q, ", ")
}

// budgetSHA is a fixture commit id, unique per repo and purpose.
func budgetSHA(repo, what string) string {
	s := fmt.Sprintf("%x", repo+"-"+what)
	for len(s) < 40 {
		s += "0"
	}
	return s[:40]
}

// passing is one completed, passing push run on sha.
func passing(id int64, sha, branch string, at time.Time) []model.WorkflowRun {
	return []model.WorkflowRun{{ID: id, Name: "ci", Path: ".github/workflows/ci.yml", HeadSHA: sha, Status: "completed", Conclusion: "success",
		Event: "push", HeadBranch: branch, CreatedAt: at, UpdatedAt: at, RunStartedAt: at}}
}

// budgetHarness builds the org-shaped dashboard on a fake whose clock
// the test moves (advance); extra is TOML appended to the config.
func budgetHarness(t *testing.T, extra ...string) (*harness, func(d time.Duration)) {
	t.Helper()
	advance := clocktest.Freeze(t, t0).Advance

	dir := t.TempDir()
	releaseCache := filepath.Join(dir, "release.json")
	waitingCache := filepath.Join(dir, "waiting.json")
	toml := fmt.Sprintf(`
[reviews]
repos = [%s]
requested_repos = [%s]
requested_orgs = ["acme"]

[display]
refresh_secs = 300
clock = false
idle_after_secs = 0

[workflows.release_pr]
enabled = true
repos = "auto"
org = "acme"
cache = %q
lease_label = "release-lease"

[workflows.waiting_runs]
enabled = true
repos = "auto"
cache = %q

[workflows.promote]
enabled = true
repos = [%s]
`, quoted(budgetReview), quoted(budgetRequested), releaseCache, waitingCache, quoted(budgetPromote)) + strings.Join(extra, "\n")
	cfg, err := config.Parse([]byte(toml), "budget.toml", config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	// both discoveries are on disk, as on any start after the first
	releasepr.SaveCache(releaseCache, "acme", acmeRepos(budgetRelease), clock.Now())
	waiting := map[string]any{"at": float64(clock.Now().UnixNano()) / float64(time.Second), "orgs": "acme", "repos": []string{}}
	var wr []string
	for _, r := range acmeRepos(budgetWaiting) {
		wr = append(wr, r.String())
	}
	waiting["repos"] = wr
	raw, _ := json.Marshal(waiting)
	if err := os.WriteFile(waitingCache, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	gh := budgetFake(t)
	set, err := workflow.Load(cfg, cfg.Reviews.Repos)
	if err != nil {
		t.Fatal(err)
	}
	mt := &meter{Client: gh, seen: map[string]bool{}, dup: map[string]int{}}
	m := New(context.Background(), Options{Config: cfg, GH: mt, Workflows: set, Me: "alice", Host: "github.com", Version: "test"})
	h := &harness{t: t, m: m, gh: gh, msgs: make(chan tea.Msg, 64)}
	budgetMeters[h] = mt
	m.sendFn = func(msg tea.Msg) { h.msgs <- msg }
	m.tp = &testPrompter{
		OpenURL: func(url string) bool { h.opened = append(h.opened, url); return true },
		Copy:    func(s string) string { h.copied = append(h.copied, s); return "test clipboard" },
	}
	return h, advance
}

// meter is the fake as the real client sends it: a REST read of a URL
// another reader of the same refresh already asked for is answered from
// that refresh's Shared, not sent again. It counts those per op (dup),
// so the budget counts requests, not calls.
type meter struct {
	*fake.Client
	mu   sync.Mutex
	seen map[string]bool
	dup  map[string]int
}

// budgetMeters finds a harness's meter.
var budgetMeters = map[*harness]*meter{}

// shared notes a REST read; a repeat within the refresh is not sent.
func (m *meter) shared(op string, key ...any) {
	k := op + fmt.Sprint(key...)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen[k] {
		m.dup[op]++
	}
	m.seen[k] = true
}

// reset starts a refresh: nothing is shared yet.
func (m *meter) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen, m.dup = map[string]bool{}, map[string]int{}
}

func (m *meter) Compare(ctx context.Context, repo model.Repo, base, head string) (ghapi.CompareResult, error) {
	m.shared("compare", repo, base, head)
	return m.Client.Compare(ctx, repo, base, head)
}

func (m *meter) TagRefs(ctx context.Context, repo model.Repo, prefix string) ([]string, error) {
	m.shared("tags", repo, prefix)
	return m.Client.TagRefs(ctx, repo, prefix)
}

func (m *meter) WorkflowRuns(ctx context.Context, repo model.Repo, sha string) ([]model.WorkflowRun, error) {
	m.shared("workflow_runs", repo, sha)
	return m.Client.WorkflowRuns(ctx, repo, sha)
}

func (m *meter) PRCommits(ctx context.Context, repo model.Repo, number int) ([]ghapi.CompareCommit, error) {
	m.shared("pr_commits", repo, number)
	return m.Client.PRCommits(ctx, repo, number)
}

func (m *meter) IsAncestor(ctx context.Context, repo model.Repo, a, b string) (bool, error) {
	m.shared("is_ancestor", repo, a, b)
	return m.Client.IsAncestor(ctx, repo, a, b)
}

func (m *meter) PendingDeployments(ctx context.Context, repo model.Repo, runID int64) ([]model.PendingDeployment, error) {
	m.shared("pending", repo, runID)
	return m.Client.PendingDeployments(ctx, repo, runID)
}

func (m *meter) RunJobs(ctx context.Context, repo model.Repo, runID int64) ([]model.WorkflowJob, error) {
	m.shared("jobs", repo, runID)
	return m.Client.RunJobs(ctx, repo, runID)
}

func (m *meter) RepoWaitingRuns(ctx context.Context, repo model.Repo) ([]model.WorkflowRun, error) {
	m.shared("repo_waiting_runs", repo)
	return m.Client.RepoWaitingRuns(ctx, repo)
}

func (m *meter) BranchRules(ctx context.Context, repo model.Repo, branch string) (model.BranchRules, error) {
	m.shared("rules", repo, branch)
	return m.Client.BranchRules(ctx, repo, branch)
}

// budgetFake is the fixture's GitHub.
func budgetFake(t *testing.T) *fake.Client {
	t.Helper()
	gh := fake.New("alice")
	gh.Open = map[model.Repo]ghapi.ListResult{}
	gh.PRs = map[model.Ident]*model.PR{}
	gh.Runs = map[string][]model.WorkflowRun{}
	gh.Releases = map[model.Repo]ghapi.ReleaseRepo{}
	gh.Promote = map[model.Repo]ghapi.PromoteSet{}
	gh.Paths = map[string]ghapi.ChangedPaths{}
	gh.Heads = map[string]string{}
	gh.BlobSHAs = map[string]string{}
	gh.Tags = map[model.Repo][]string{}
	gh.Compares = map[string]ghapi.CompareResult{}
	gh.RepoRuns = map[model.Repo][]model.WorkflowRun{}
	gh.Labelled = map[model.Repo]map[string][]*model.Issue{}
	runID := int64(1000)
	ran := func(sha, branch string, at time.Time) {
		runID++
		gh.Runs[sha] = passing(runID, sha, branch, at)
	}
	ago := func(d time.Duration) *time.Time { v := t0.Add(-d); return &v }
	for _, name := range budgetReview {
		r := acmeRepo(name)
		a := pr(r, 101, "widen the deploy role for "+name, "bob", false)
		a.HeadRefOid = budgetSHA(name, "101")
		b := pr(r, 102, "theme for "+name, "carol", false)
		b.HeadRefOid = budgetSHA(name, "102")
		gh.Open[r] = ghapi.ListResult{PRs: []*model.PR{a, b}, Issues: []*model.Issue{issue(r, 7, "rotate the signing keys", "carol")}}
		ran(a.HeadRefOid, a.HeadRefName, t0.Add(-time.Hour))
		ran(b.HeadRefOid, b.HeadRefName, t0.Add(-time.Hour))
	}
	for i, name := range budgetRequested {
		r := acmeRepo(name)
		p := pr(r, 200+i, "add a field to "+name, "dave", false)
		p.HeadRefOid = budgetSHA(name, "req")
		p.BaseRefName = "dev"
		gh.Requested = append(gh.Requested, p)
		ran(p.HeadRefOid, p.HeadRefName, t0.Add(-time.Hour))
	}
	// a repo nobody listed asks for a review too: only the org search finds it
	other := pr(acmeRepo("labs"), 5, "try a new cache", "erin", false)
	other.HeadRefOid = budgetSHA("labs", "req")
	gh.Requested = append(gh.Requested, other)
	ran(other.HeadRefOid, other.HeadRefName, t0.Add(-time.Hour))

	stageCommits := []ghapi.CompareCommit{}
	for _, name := range budgetPromote {
		r := acmeRepo(name)
		merged := func(n int, base, head, title string, at *time.Time) *model.PR {
			p := &model.PR{Repo: r, Number: n, Title: title, State: "MERGED", BaseRefName: base, HeadRefName: head,
				HeadRefOid: budgetSHA(name, fmt.Sprintf("h%d", n)), CreatedAt: at.Add(-time.Hour), UpdatedAt: *at, MergedAt: at,
				MergeCommit: &model.MergeCommit{Oid: budgetSHA(name, fmt.Sprintf("m%d", n))}}
			p.Author.Login = "bob"
			return p
		}
		f1 := merged(11, "dev", "feat-a", "feature a", ago(72*time.Hour))
		f2 := merged(12, "dev", "feat-b", "feature b", ago(48*time.Hour))
		f3 := merged(13, "dev", "feat-c", "feature c", ago(24*time.Hour))
		s1 := merged(21, "stage", "promote/11-stage", "promote #11", ago(60*time.Hour))
		o1 := &model.PR{Repo: r, Number: 22, Title: "promote #12", State: "OPEN", BaseRefName: "stage", HeadRefName: "promote/12-stage",
			HeadRefOid: budgetSHA(name, "h22"), CreatedAt: t0.Add(-6 * time.Hour), UpdatedAt: t0.Add(-6 * time.Hour)}
		o1.Author.Login = "bob"
		p1 := merged(31, "main", "release/2026-10-14", "release 2026-10-14", ago(7*24*time.Hour))
		gh.Promote[r] = ghapi.PromoteSet{FirstMerged: []*model.PR{f1, f2, f3}, StageMerged: []*model.PR{s1}, StageOpen: []*model.PR{o1}, ProdMerged: []*model.PR{p1}}
		gh.Tags[r] = []string{"go/21"}
		parent := "base"
		if n := len(stageCommits); n > 0 {
			parent = stageCommits[n-1].SHA
		}
		stageCommits = append(stageCommits, ghapi.CompareCommit{SHA: s1.MergeCommit.Oid, Message: "Merge pull request #21 from acme/promote/11-stage", Parents: []string{parent}})
		// #13, which no staging PR names, is not on staging by its files
		// either: the content proof reads its paths, its blobs and the
		// first tier's tip, and it stays listed
		gh.Paths[fmt.Sprintf("%s#13", r)] = ghapi.ChangedPaths{Head: f3.HeadRefOid, Base: "dev", Total: 1, Paths: []string{"c.txt"}}
		gh.Heads[r.String()+"@dev"] = budgetSHA(name, "devtip")
		gh.BlobSHAs[f3.MergeCommit.Oid+":c.txt"] = "c1"
		gh.BlobSHAs[budgetSHA(name, "devtip")+":c.txt"] = "c1"
		ran(f2.MergeCommit.Oid, "dev", t0.Add(-48*time.Hour))
		ran(f3.MergeCommit.Oid, "dev", t0.Add(-24*time.Hour))
		ran(s1.MergeCommit.Oid, "stage", t0.Add(-60*time.Hour))
	}
	gh.Compares["main...stage"] = ghapi.CompareResult{AheadBy: len(stageCommits), TotalCommits: len(stageCommits), Commits: stageCommits,
		BaseSHA: "base", MergeBaseSHA: "base"}
	gh.BlobSHAs[stageCommits[len(stageCommits)-1].SHA+":c.txt"] = "c0"
	for _, name := range budgetRelease {
		r := acmeRepo(name)
		open := &model.PR{Repo: r, Number: 40, Title: "release 2026-10-21", State: "OPEN", BaseRefName: "main", HeadRefName: "release/2026-10-21",
			HeadRefOid: budgetSHA(name, "rel40"), CreatedAt: t0.Add(-2 * time.Hour), UpdatedAt: t0.Add(-time.Hour)}
		open.Author.Login = "release-bot"
		at := t0.Add(-3 * time.Hour)
		done := &model.PR{Repo: r, Number: 39, Title: "release 2026-10-20", State: "MERGED", BaseRefName: "main", HeadRefName: "release/2026-10-20",
			HeadRefOid: budgetSHA(name, "rel39"), CreatedAt: at.Add(-time.Hour), UpdatedAt: at, MergedAt: &at,
			MergeCommit: &model.MergeCommit{Oid: budgetSHA(name, "rel39m")}}
		done.Author.Login = "release-bot"
		gh.Releases[r] = ghapi.ReleaseRepo{Name: r.String(), ProdOid: budgetSHA(name, "prod"), StageOid: budgetSHA(name, "stage"), PRs: []*model.PR{open, done}}
		ran(open.HeadRefOid, open.HeadRefName, t0.Add(-time.Hour))
		ran(done.MergeCommit.Oid, "main", at)
		if _, ok := gh.Tags[r]; !ok {
			gh.Tags[r] = []string{"go/21"}
		}
	}
	for _, name := range budgetWaiting {
		gh.RepoRuns[acmeRepo(name)] = nil // nothing waits
	}
	gh.Labelled[acmeRepo("infra")] = map[string][]*model.Issue{"release-lease": {}}
	return gh
}

// budgetGraphQL is every fake read that is a GraphQL request on the
// real client, and how many requests one call of it costs in this
// fixture (the list reads four repos a request; each release repo is
// a request of its own; a promote search is one request).
func budgetGraphQL() map[string]int {
	return map[string]int{
		"list": (len(budgetReview) + 3) / 4, "requested": 1, "requested_orgs": 1, "open_into": 1,
		"releases": len(budgetRelease), "promote_prs": 1, "pr_detail": 1, "pr_head": 1, "issue_detail": 1,
		"users": 1, "comments": 1, "labelled": 1, "fortress": 1, "since": 1,
		"changed_paths": 1, "blob_oids": 1,
	}
}

// budget is one refresh's requests, by fake op and by kind; shared
// are the REST reads another reader of the refresh already sent.
type budget struct {
	reads         map[string]int
	graphql, rest int
	shared        int
}

func (b budget) String() string {
	keys := slices.Sorted(maps.Keys(b.reads))
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, b.reads[k]))
	}
	return fmt.Sprintf("graphql %d, rest %d (%d shared): %s", b.graphql, b.rest, b.shared, strings.Join(parts, " "))
}

// measure runs fn and returns the reads it made.
func measure(h *harness, fn func()) budget {
	h.t.Helper()
	mt := budgetMeters[h]
	mt.reset()
	before := maps.Clone(h.gh.Reads)
	fn()
	h.pump()
	out := budget{reads: map[string]int{}}
	cost := budgetGraphQL()
	for op, n := range h.gh.Reads {
		d := n - before[op] - mt.dup[op]
		out.shared += mt.dup[op]
		if d == 0 {
			continue
		}
		out.reads[op] = d
		if c, ok := cost[op]; ok {
			out.graphql += d * c
		} else {
			out.rest += d
		}
	}
	return out
}

// TestRefreshBudget pins the org-shaped config's reads: the first load,
// then a steady refresh refresh_secs later with nothing changed.
func TestRefreshBudget(t *testing.T) {
	h, advance := budgetHarness(t)
	first := measure(h, func() { h.m.Init() })
	if !h.m.fullyLoaded || h.m.errText != "" {
		t.Fatalf("the first load did not land whole: err %q, warn %q", h.m.errText, h.m.warn)
	}
	advance(300 * time.Second)
	steady := measure(h, func() { h.m.refresh(false) })
	t.Logf("first load:     %s", first)
	t.Logf("steady refresh: %s", steady)

	// the fixture is read whole: every promote repo's changes, every
	// release repo's two releases, the org's review request
	if st, _ := h.m.wfState[promote.Name].(*promote.State); st == nil || len(st.Repos) != len(budgetPromote) || len(st.Changes()) != 3*len(budgetPromote) {
		t.Errorf("promote state %+v", st)
	}
	if st, _ := h.m.wfState[releasepr.Name].(*releasepr.State); st == nil || len(st.Releases) != 2*len(budgetRelease) {
		t.Errorf("release state %+v", st)
	}
	if !slices.ContainsFunc(h.m.allPRs, func(p *model.PR) bool { return p.Repo == acmeRepo("labs") }) || len(h.m.allPRs) != 2*len(budgetReview)+len(budgetRequested)+1 {
		t.Errorf("the list is not the fixture's: %d PRs", len(h.m.allPRs))
	}

	// rules=2: the no-review reader reads each listed repo's base
	// branch rules, every refresh (conditionally)
	// changed_paths, blob_oids and branch_head: the content proof of each
	// promote repo's #13, which no staging PR names. Its paths and blobs
	// are read once (two blob rounds: staging's and the change's own,
	// then the first tier's tip's); the tip moves, so it is read every
	// refresh while a listed change needs it (conditionally)
	wantFirst := budget{graphql: 26, rest: 61, reads: map[string]int{
		"list": 1, "requested_orgs": 1, "releases": 1, "labelled": 1, "since": 3, "promote_prs": 4,
		"compare": 5, "tags": 10, "pr_commits": 4, "repo_waiting_runs": 3, "workflow_runs": 33, "rules": 2,
		"changed_paths": 4, "blob_oids": 8, "branch_head": 4,
	}}
	wantSteady := budget{graphql: 14, rest: 28, reads: map[string]int{
		"list": 1, "requested_orgs": 1, "releases": 1, "labelled": 1, "since": 3, "promote_prs": 4,
		"compare": 5, "tags": 10, "repo_waiting_runs": 3, "workflow_runs": 4, "rules": 2,
		"branch_head": 4,
	}}
	check := func(what string, got, want budget) {
		if got.graphql != want.graphql || got.rest != want.rest || !maps.Equal(got.reads, want.reads) {
			t.Errorf("%s:\n got  %s\n want %s", what, got, want)
		}
	}
	check("first load", first, wantFirst)
	check("steady refresh", steady, wantSteady)
}
