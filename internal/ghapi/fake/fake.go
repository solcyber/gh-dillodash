// Package fake is a ghapi.Client that serves canned data from maps and
// records every mutating call, for the UI's tests.
package fake

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// Call is one recorded mutation.
type Call struct {
	Op      string // approve, request_changes, dismiss_review, comment, merge, approve_deployments, reject_deployments, dispatch, dispatch_workflow, rerun, rerun_failed, cancel_run, add_labels, remove_label, add_assignees, remove_assignees, set_state
	Repo    model.Repo
	Number  int
	Body    string         // review/comment body, or the deployment comment
	SHA     string         // merge: the expected head; approve: the commit reviewed
	Title   string         // merge: the commit title
	Method  string         // merge: merge/squash/rebase
	RunID   int64          // approve_deployments
	EnvIDs  []int64        // approve_deployments
	Event   string         // dispatch: the event type
	Payload map[string]any // dispatch: the client payload
	ID      int64          // comment: the id handed back (1, 2, ... per fake); dismiss_review: the review id
	File    string         // dispatch_workflow: the workflow file
	Ref     string         // dispatch_workflow: the ref
	Names   []string       // add_labels, remove_label: the labels; add/remove_assignees: the logins
	State   string         // set_state: "open" or "closed"
	Reason  string         // set_state: completed, not_planned or ""
	// create_branch, delete_ref, commit_on_branch, create_pr, create_tag:
	// Ref is the branch, ref or tag; SHA the target or expected head;
	// Title the headline or PR title; Body the body or tag message;
	// Names the paths written ("+path") and deleted ("-path"); Event the
	// PR's base.
}

// Client is the fake. Fill the maps, then hand it to the UI; every
// mutating call lands in Calls (and the typed Approvals/Comments/Merges/
// DeployApprovals), and Fail[op] makes that op return the error.
// All methods are safe for concurrent use.
type Client struct {
	mu sync.Mutex

	// User is Whoami's answer.
	User string
	// Hidden are repos the token cannot see (FindNumber leaves them out).
	Hidden map[model.Repo]bool
	// Finds counts FindNumber's requests.
	Finds int
	// HostName is Host's answer ("github.com" when empty); Source is
	// TokenSource's ("keyring" when empty).
	HostName string
	Source   string
	// Rate is LastRate's answer.
	Rate *model.RateLimit

	// Requested are ListRequested's PRs (the ones in the asked repos are
	// served; Repo must be set). OrgsCapped makes ListRequestedOrgs say
	// its search hit its page (Capped), as a busy organization's does;
	// OrgsPartial, that one of its searches failed (Partial), serving
	// none of the PRs.
	Requested   []*model.PR
	OrgsCapped  bool
	OrgsPartial bool
	// OpenInto are ListOpenInto's PRs (the ones in the asked repos whose
	// base is the asked branch and that are not drafts are served).
	OpenInto []*model.PR
	// Open is ListOpen's answer per repo; a repo missing from the map
	// gets a "repository not visible" Err.
	Open map[model.Repo]ghapi.ListResult
	// PRs are PRDetail's answers; a missing one is "not a pull request".
	PRs map[model.Ident]*model.PR
	// Issues are IssueDetail's answers.
	Issues map[model.Ident]*model.Issue
	// Users are AssignableUsers' answers.
	Users map[model.Repo][]model.Actor
	// Comments are PRComments' answers.
	Comments map[model.Ident][]model.Comment
	// Labelled are IssuesWithLabel's answers, keyed by repo then label.
	Labelled map[model.Repo]map[string][]*model.Issue
	// Runs are WorkflowRuns' answers per head SHA; WaitingRuns filters
	// them to Status == "waiting".
	Runs map[string][]model.WorkflowRun
	// RepoRuns are RepoWaitingRuns' answers per repo, filtered to Status
	// "waiting"; RepoFail makes one repo's RepoWaitingRuns fail (Fail
	// ["repo_waiting_runs"] fails every repo).
	RepoRuns map[model.Repo][]model.WorkflowRun
	RepoFail map[model.Repo]error
	// Pending are PendingDeployments' answers per run id.
	Pending map[int64][]model.PendingDeployment
	// Deploys are Deployments' answers keyed "owner/name@env" (served
	// newest first, one at most), DeployStatuses DeploymentStatuses' per
	// deployment id (one at most); DeployFail makes one repo's reads fail.
	Deploys        map[string][]model.Deployment
	DeployStatuses map[int64][]model.DeploymentStatus
	DeployFail     map[model.Repo]error
	// FileRuns are WorkflowFileRuns' answers keyed "owner/name:file"; the
	// fake filters them by event and by created at or after since.
	FileRuns map[string][]model.WorkflowRun
	// HeadIndexLag makes WorkflowHeadRuns with a head SHA answer nothing
	// (GitHub's head index not caught up yet); its pages without one
	// still list the runs.
	HeadIndexLag bool
	// Jobs are RunJobs' answers per run id.
	Jobs map[int64][]model.WorkflowJob
	// Files are PRFiles' answers.
	Files map[model.Ident][]model.PRFile
	// Diffs are PRDiff's answers.
	Diffs map[model.Ident]string
	// Compares are Compare's answers keyed by "base...head".
	Compares map[string]ghapi.CompareResult
	// Tags are TagRefs' answers per repo (filtered by prefix).
	Tags map[model.Repo][]string
	// Branches are BranchRefs' answers per repo (filtered by prefix).
	Branches map[model.Repo][]string
	// Orgs are OrgRepos' answers.
	Orgs map[string][]model.RepoListing
	// RepoRulesets are Rulesets' answers; RulesetFail makes one repo's
	// Rulesets fail (Fail["rulesets"] fails every repo).
	RepoRulesets map[model.Repo][]model.Ruleset
	RulesetFail  map[model.Repo]error
	// Envs are Environments' answers; EnvReads counts the reads.
	Envs     map[model.Repo][]model.Environment
	EnvReads int
	// FortressData is Fortress's answer.
	FortressData map[model.Repo]ghapi.FortressData
	// Releases is ReleasePRs' answer.
	Releases map[model.Repo]ghapi.ReleaseRepo
	// FileData is FileContents' answer, keyed "owner/name:path", or
	// "owner/name@ref:path" for one ref alone.
	FileData map[string][]byte

	// Promote are PromoteSearch's answers per repo; Ancestors IsAncestor's,
	// keyed "a..b" (absent: false); Changes CommitChange's per sha;
	// BlobSHAs BlobAt's, keyed "ref:path" (absent: no such file);
	// BlobData BlobBase64's per blob sha; Heads BranchHead's, keyed
	// "owner/name@branch". A successful CreateBranch sets Heads, and
	// CommitOnBranch moves it to "c0mmit<n>".
	Promote   map[model.Repo]ghapi.PromoteSet
	Ancestors map[string]bool
	// PromoteAsked are the queries PromoteSearch was asked, in order;
	// PromoteCap, when set, is the most PRs of one repo a search of
	// several repos answers before it names that repo Short.
	PromoteAsked []ghapi.PromoteQuery
	PromoteCap   int
	// PromoteFail fails a one-repo PromoteSearch of a repo, and
	// PromoteNotes is the note one carries.
	PromoteFail  map[model.Repo]error
	PromoteNotes map[model.Repo]string
	// Commits are PRCommits' answers (absent: none).
	Commits  map[model.Ident][]ghapi.CompareCommit
	Changes  map[string]model.CommitChange
	BlobSHAs map[string]string
	BlobData map[string]string
	Heads    map[string]string
	// HeadReads, then AnyHead, are the heads PRHead answers for a PR not
	// in PRs: a test that hands a workflow its PR directly says what
	// GitHub would answer when the head is read again before a post.
	HeadReads map[model.Ident]string
	AnyHead   string
	// NextPR is the number CreatePR hands back (0: 900).
	NextPR int

	// Sinces is what MergedSince answers per repo (every merged PR and
	// the two trees; the call filters by its moment), and SinceAsked the
	// moments it was asked for.
	Sinces     map[model.Repo]ghapi.Since
	SinceAsked []time.Time
	// Rules is what BranchRules answers, by "owner/name@branch".
	Rules map[string]model.BranchRules
	// Paths is what ChangedPaths answers, by "owner/name#N"; a PR not
	// there is not answered for.
	Paths map[string]ghapi.ChangedPaths
	// Teams is each "org/team"'s members for TeamMember; a team that is
	// not in the map is unreadable.
	Teams map[string][]string
	// LabelDefs are RepoLabels' answers.
	LabelDefs map[model.Repo][]model.Label

	// Fail makes the named op return the error: whoami, team_member, list, pr_detail,
	// issue_detail, users, comments, labelled, approve, request_changes,
	// dismiss_review, comment, dispatch, dispatch_workflow, merge,
	// waiting_runs, repo_waiting_runs, pending, deployments,
	// deployment_statuses, approve_deployments,
	// reject_deployments, rerun, rerun_failed, cancel_run, job_logs,
	// workflow_runs, file_runs, jobs, files, diff, compare, tags,
	// org_repos, rulesets, fortress, releases, repo_labels, add_labels,
	// remove_label, add_assignees, remove_assignees, set_state.
	Fail map[string]error

	// JobLog is JobLogs' answer per job id.
	JobLog map[int64]string

	// Merge is MergePR's answer when it succeeds (zero: sha "m3rge"+sha[:3],
	// merged true).
	Merge ghapi.MergeResult

	// Calls records every mutating call in order.
	Calls []Call
	// Approvals are the PR numbers approved, Comments the (number, body)
	// pairs posted, Merges the merge calls, DeployApprovals the
	// deployment approvals — the typed views of Calls.
	Approvals       []int
	CommentsPosted  []Call
	Merges          []Call
	DeployApprovals []Call
	Dispatches      []Call
	// RunActions are the re-run, re-run-failed and cancel calls.
	RunActions []Call
	// Reads counts every read op by name, for tests that assert caching.
	Reads map[string]int

	// BeforeOp, when set, runs before an op is served (reads and writes
	// alike, by the names Fail uses), and AfterCall after a mutating call
	// is recorded; neither holds the lock, so they may call Mutate. A
	// demo moves its fixture along with them.
	BeforeOp  func(op string)
	AfterCall func(c Call)
}

// Mutate runs fn with the fake's lock held, so a hook can swap the
// canned answers between two calls.
func (f *Client) Mutate(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

var _ ghapi.Client = (*Client)(nil)

// New is an empty fake whose Whoami answers user.
func New(user string) *Client {
	return &Client{User: user, Fail: map[string]error{}, Reads: map[string]int{}}
}

func (f *Client) fail(op string) error {
	if f.BeforeOp != nil {
		f.BeforeOp(op)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Reads == nil {
		f.Reads = map[string]int{}
	}
	f.Reads[op]++
	return f.Fail[op]
}

func (f *Client) record(c Call) {
	f.mu.Lock()
	f.recordLocked(c)
	f.mu.Unlock()
	f.after(c)
}

func (f *Client) after(c Call) {
	if f.AfterCall != nil {
		f.AfterCall(c)
	}
}

// recordLocked is record with f.mu held.
func (f *Client) recordLocked(c Call) {
	f.Calls = append(f.Calls, c)
	switch c.Op {
	case "approve":
		f.Approvals = append(f.Approvals, c.Number)
	case "comment":
		f.CommentsPosted = append(f.CommentsPosted, c)
	case "merge":
		f.Merges = append(f.Merges, c)
	case "approve_deployments":
		f.DeployApprovals = append(f.DeployApprovals, c)
	case "dispatch", "dispatch_workflow":
		f.Dispatches = append(f.Dispatches, c)
	case "rerun", "rerun_failed", "cancel_run":
		f.RunActions = append(f.RunActions, c)
	}
}

// CallsFor is every recorded call of one op.
func (f *Client) CallsFor(op string) []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Call
	for _, c := range f.Calls {
		if c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

// FindNumber answers from PRs and Issues; a repo in Hidden is one the
// token cannot see (left out). Each call is recorded as a "find_number"
// call, so a test can count the requests.
func (f *Client) FindNumber(ctx context.Context, repos []model.Repo, number int) (map[model.Repo]string, error) {
	if err := f.fail("find_number"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Finds++
	out := map[model.Repo]string{}
	for _, r := range repos {
		if f.Hidden[r] {
			continue
		}
		id := model.Ident{Repo: r, Number: number}
		switch {
		case f.PRs[id] != nil:
			out[r] = ghapi.FoundPR
		case f.Issues[id] != nil:
			out[r] = ghapi.FoundIssue
		default:
			out[r] = ""
		}
	}
	return out, nil
}

// Whoami is User.
func (f *Client) Whoami(ctx context.Context) (string, error) {
	if err := f.fail("whoami"); err != nil {
		return "", err
	}
	return f.User, nil
}

// TeamMember answers from Teams.
func (f *Client) TeamMember(ctx context.Context, org, team, login string) (ghapi.TeamMembership, error) {
	if err := f.fail("team_member"); err != nil {
		return ghapi.TeamMembership{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	members, ok := f.Teams[org+"/"+team]
	if !ok {
		return ghapi.TeamMembership{}, nil
	}
	for _, m := range members {
		if strings.EqualFold(m, login) {
			return ghapi.TeamMembership{Member: true, Readable: true}, nil
		}
	}
	return ghapi.TeamMembership{Readable: true}, nil
}

// Host is HostName, or github.com.
func (f *Client) Host() string {
	if f.HostName == "" {
		return "github.com"
	}
	return f.HostName
}

// TokenSource is Source, or keyring.
func (f *Client) TokenSource() string {
	if f.Source == "" {
		return "keyring"
	}
	return f.Source
}

// ChangedPaths serves Paths; a PR not there is absent from the answer.
func (f *Client) ChangedPaths(ctx context.Context, repo model.Repo, nums []int) (map[int]ghapi.ChangedPaths, error) {
	if err := f.fail("changed_paths"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[int]ghapi.ChangedPaths{}
	for _, n := range nums {
		if v, ok := f.Paths[fmt.Sprintf("%s#%d", repo, n)]; ok {
			v.Paths = append([]string(nil), v.Paths...)
			out[n] = v
		}
	}
	return out, nil
}

// BranchRules serves Rules["owner/name@branch"]; a branch not there has
// rules that ask for nothing.
func (f *Client) BranchRules(ctx context.Context, repo model.Repo, branch string) (model.BranchRules, error) {
	if err := f.fail("rules"); err != nil {
		return model.BranchRules{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.Rules[repo.String()+"@"+branch]; ok {
		r.Known = true
		return r, nil
	}
	return model.BranchRules{Known: true}, nil
}

// ListRequestedOrgs serves the Requested PRs whose owner is one of orgs
// and whose repo is not skipped.
func (f *Client) ListRequestedOrgs(ctx context.Context, orgs []string, skip []model.Repo) (ghapi.ListResult, error) {
	if err := f.fail("requested_orgs"); err != nil {
		return ghapi.ListResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := ghapi.ListResult{Capped: f.OrgsCapped, Partial: f.OrgsPartial}
	if f.OrgsPartial {
		out.Notes = []string{"requested orgs: a search failed (timeout)"}
		return out, nil
	}
next:
	for _, p := range f.Requested {
		for _, r := range skip {
			if p.Repo == r {
				continue next
			}
		}
		for _, o := range orgs {
			if strings.EqualFold(p.Repo.Owner, o) {
				out.PRs = append(out.PRs, p)
				break
			}
		}
	}
	return out, nil
}

// LastRate is Rate.
func (f *Client) LastRate() *model.RateLimit {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Rate
}

// ListRequested serves the Requested PRs in repos.
func (f *Client) ListRequested(ctx context.Context, repos []model.Repo) (ghapi.ListResult, error) {
	if err := f.fail("requested"); err != nil {
		return ghapi.ListResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out ghapi.ListResult
	for _, p := range f.Requested {
		for _, r := range repos {
			if p.Repo == r {
				out.PRs = append(out.PRs, p)
				break
			}
		}
	}
	return out, nil
}

// ListOpen serves Open; every PR and issue is tagged with its repo, so a
// fixture may leave Repo unset. A repo missing from Open gets Err.
func (f *Client) ListOpen(ctx context.Context, repos []model.Repo) (map[model.Repo]ghapi.ListResult, error) {
	if err := f.fail("list"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[model.Repo]ghapi.ListResult, len(repos))
	for _, r := range repos {
		lr, ok := f.Open[r]
		if !ok {
			out[r] = ghapi.ListResult{Err: &ghapi.Error{Message: "repository not visible to this token: not found"}}
			continue
		}
		for _, p := range lr.PRs {
			if p.Repo.IsZero() {
				p.Repo = r
			}
		}
		for _, i := range lr.Issues {
			if i.Repo.IsZero() {
				i.Repo = r
			}
		}
		out[r] = lr
	}
	return out, nil
}

// PRDetail serves PRs.
func (f *Client) PRDetail(ctx context.Context, repo model.Repo, number int) (*model.PR, error) {
	if err := f.fail("pr_detail"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.PRs[model.Ident{Repo: repo, Number: number}]
	if !ok {
		return nil, &ghapi.Error{Message: fmt.Sprintf("#%d is not a pull request in %s", number, repo), NotFound: true}
	}
	// a copy, as the real client's every read is a new object: the
	// caller enriches its answer, and two reads run side by side
	c := *p
	c.Ext = maps.Clone(p.Ext)
	if c.Repo.IsZero() {
		c.Repo = repo
	}
	return &c, nil
}

// PRHead serves the head, state and base of PRs (no base for a PR not
// in PRs).
func (f *Client) PRHead(ctx context.Context, repo model.Repo, number int) (string, string, string, error) {
	if err := f.fail("pr_head"); err != nil {
		return "", "", "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := model.Ident{Repo: repo, Number: number}
	p, ok := f.PRs[id]
	if !ok {
		if h, ok := f.HeadReads[id]; ok {
			return h, "OPEN", "", nil
		}
		if f.AnyHead != "" {
			return f.AnyHead, "OPEN", "", nil
		}
		return "", "", "", &ghapi.Error{Message: fmt.Sprintf("#%d is not a pull request in %s", number, repo), NotFound: true}
	}
	return p.HeadRefOid, p.State, p.BaseRefName, nil
}

// IssueDetail serves Issues.
func (f *Client) IssueDetail(ctx context.Context, repo model.Repo, number int) (*model.Issue, error) {
	if err := f.fail("issue_detail"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	i, ok := f.Issues[model.Ident{Repo: repo, Number: number}]
	if !ok {
		return nil, &ghapi.Error{Message: fmt.Sprintf("#%d is not an issue in %s", number, repo), NotFound: true}
	}
	c := *i // a new object per read, as the real client's
	if c.Repo.IsZero() {
		c.Repo = repo
	}
	return &c, nil
}

// AssignableUsers serves Users.
func (f *Client) AssignableUsers(ctx context.Context, repo model.Repo) ([]model.Actor, error) {
	if err := f.fail("users"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.Actor(nil), f.Users[repo]...), nil
}

// PRComments serves Comments.
func (f *Client) PRComments(ctx context.Context, repo model.Repo, number int) ([]model.Comment, error) {
	if err := f.fail("comments"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.Comment(nil), f.Comments[model.Ident{Repo: repo, Number: number}]...), nil
}

// IssueBodiesWithLabel serves Labelled as IssuesWithLabel does, without
// their comments. It counts (and fails) as the same "labelled" read: one
// GraphQL request either way.
func (f *Client) IssueBodiesWithLabel(ctx context.Context, repo model.Repo, label string, first int) ([]*model.Issue, error) {
	full, err := f.IssuesWithLabel(ctx, repo, label, first)
	if err != nil {
		return nil, err
	}
	out := make([]*model.Issue, len(full))
	for i, is := range full {
		cp := *is
		cp.Comments = model.Comments{}
		out[i] = &cp
	}
	return out, nil
}

// IssuesWithLabel serves Labelled, at most first of them.
func (f *Client) IssuesWithLabel(ctx context.Context, repo model.Repo, label string, first int) ([]*model.Issue, error) {
	if err := f.fail("labelled"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]*model.Issue(nil), f.Labelled[repo][label]...)
	if first > 0 && len(out) > first {
		out = out[:first]
	}
	for _, i := range out {
		if i.Repo.IsZero() {
			i.Repo = repo
		}
	}
	return out, nil
}

// Approve records the approval.
func (f *Client) Approve(ctx context.Context, repo model.Repo, number int, body, headSHA string) error {
	if err := f.fail("approve"); err != nil {
		return err
	}
	f.record(Call{Op: "approve", Repo: repo, Number: number, Body: body, SHA: headSHA})
	return nil
}

// Comment records the comment.
func (f *Client) Comment(ctx context.Context, repo model.Repo, number int, body string) error {
	_, err := f.PostComment(ctx, repo, number, body)
	return err
}

// PostComment records the comment and hands back its id: the count of
// comments posted so far (1, 2, ...).
func (f *Client) PostComment(ctx context.Context, repo model.Repo, number int, body string) (int64, error) {
	if err := f.fail("comment"); err != nil {
		return 0, err
	}
	f.mu.Lock()
	id := int64(len(f.CommentsPosted) + 1) // under the same lock as the record: two posts never share an id
	c := Call{Op: "comment", Repo: repo, Number: number, Body: body, ID: id}
	f.recordLocked(c)
	f.mu.Unlock()
	f.after(c)
	return id, nil
}

// RepoLabels serves LabelDefs.
func (f *Client) RepoLabels(ctx context.Context, repo model.Repo) ([]model.Label, error) {
	if err := f.fail("repo_labels"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.Label(nil), f.LabelDefs[repo]...), nil
}

// AddLabels records the labels added.
func (f *Client) AddLabels(ctx context.Context, repo model.Repo, number int, labels []string) error {
	if err := f.fail("add_labels"); err != nil {
		return err
	}
	f.record(Call{Op: "add_labels", Repo: repo, Number: number, Names: append([]string(nil), labels...)})
	f.editItem(repo, number, func(ls *[]string, _ *[]string, _ *string) {
		for _, l := range labels {
			if !slices.Contains(*ls, l) {
				*ls = append(*ls, l)
			}
		}
	})
	return nil
}

// RemoveLabel records the label removed.
func (f *Client) RemoveLabel(ctx context.Context, repo model.Repo, number int, label string) error {
	if err := f.fail("remove_label"); err != nil {
		return err
	}
	f.record(Call{Op: "remove_label", Repo: repo, Number: number, Names: []string{label}})
	f.editItem(repo, number, func(ls *[]string, _ *[]string, _ *string) {
		*ls = slices.DeleteFunc(*ls, func(x string) bool { return x == label })
	})
	return nil
}

// AddAssignees records the logins assigned.
func (f *Client) AddAssignees(ctx context.Context, repo model.Repo, number int, logins []string) error {
	if err := f.fail("add_assignees"); err != nil {
		return err
	}
	f.record(Call{Op: "add_assignees", Repo: repo, Number: number, Names: append([]string(nil), logins...)})
	f.editItem(repo, number, func(_ *[]string, as *[]string, _ *string) {
		for _, l := range logins {
			if !slices.Contains(*as, l) {
				*as = append(*as, l)
			}
		}
	})
	return nil
}

// RemoveAssignees records the logins unassigned.
func (f *Client) RemoveAssignees(ctx context.Context, repo model.Repo, number int, logins []string) error {
	if err := f.fail("remove_assignees"); err != nil {
		return err
	}
	f.record(Call{Op: "remove_assignees", Repo: repo, Number: number, Names: append([]string(nil), logins...)})
	f.editItem(repo, number, func(_ *[]string, as *[]string, _ *string) {
		*as = slices.DeleteFunc(*as, func(x string) bool { return slices.Contains(logins, x) })
	})
	return nil
}

// SetIssueState records the close or reopen.
func (f *Client) SetIssueState(ctx context.Context, repo model.Repo, number int, state, reason string) error {
	if err := f.fail("set_state"); err != nil {
		return err
	}
	f.record(Call{Op: "set_state", Repo: repo, Number: number, State: state, Reason: reason})
	f.editItem(repo, number, func(_ *[]string, _ *[]string, st *string) { *st = strings.ToUpper(state) })
	return nil
}

// editItem applies a write to what the detail reads serve, as GitHub
// would: the issue or PR is replaced by an edited copy, never edited in
// place (a list may hold the old object).
func (f *Client) editItem(repo model.Repo, number int, edit func(labels, assignees *[]string, state *string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := model.Ident{Repo: repo, Number: number}
	if i, ok := f.Issues[id]; ok && i != nil {
		c := *i
		ls, as, st := c.Labels.Names(), actorLogins(c.Assignees.Nodes), c.State
		edit(&ls, &as, &st)
		c.Labels.Nodes, c.State = labelsOf(ls), st
		c.Assignees.Nodes = actorsOf(as)
		f.Issues[id] = &c
	}
	if p, ok := f.PRs[id]; ok && p != nil {
		c := *p
		ls, as, st := c.Labels.Names(), []string(nil), c.State
		edit(&ls, &as, &st)
		c.Labels.Nodes, c.State = labelsOf(ls), st
		f.PRs[id] = &c
	}
}

func labelsOf(names []string) []model.Label {
	out := make([]model.Label, len(names))
	for i, n := range names {
		out[i] = model.Label{Name: n}
	}
	return out
}

func actorsOf(logins []string) []model.Actor {
	out := make([]model.Actor, len(logins))
	for i, l := range logins {
		out[i] = model.Actor{Login: l}
	}
	return out
}

func actorLogins(as []model.Actor) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.Login
	}
	return out
}

// Dispatch records the repository_dispatch event.
func (f *Client) Dispatch(ctx context.Context, repo model.Repo, eventType string, payload map[string]any) error {
	if err := f.fail("dispatch"); err != nil {
		return err
	}
	f.record(Call{Op: "dispatch", Repo: repo, Event: eventType, Payload: payload})
	return nil
}

// RequestChanges records a REQUEST_CHANGES review.
func (f *Client) RequestChanges(ctx context.Context, repo model.Repo, number int, body string) error {
	if err := f.fail("request_changes"); err != nil {
		return err
	}
	f.record(Call{Op: "request_changes", Repo: repo, Number: number, Body: body})
	return nil
}

// DismissReview records a review dismissal.
func (f *Client) DismissReview(ctx context.Context, repo model.Repo, number int, reviewID int64, message string) error {
	if err := f.fail("dismiss_review"); err != nil {
		return err
	}
	f.record(Call{Op: "dismiss_review", Repo: repo, Number: number, ID: reviewID, Body: message})
	return nil
}

// DispatchWorkflow records a workflow_dispatch.
func (f *Client) DispatchWorkflow(ctx context.Context, repo model.Repo, file, ref string, inputs map[string]any) error {
	if err := f.fail("dispatch_workflow"); err != nil {
		return err
	}
	f.record(Call{Op: "dispatch_workflow", Repo: repo, File: file, Ref: ref, Payload: inputs})
	return nil
}

// RejectDeployments records a deployment rejection.
func (f *Client) RejectDeployments(ctx context.Context, repo model.Repo, runID int64, envIDs []int64, comment string) error {
	if err := f.fail("reject_deployments"); err != nil {
		return err
	}
	f.record(Call{Op: "reject_deployments", Repo: repo, RunID: runID, EnvIDs: append([]int64(nil), envIDs...), Body: comment})
	return nil
}

// RerunRun records a re-run.
func (f *Client) RerunRun(ctx context.Context, repo model.Repo, runID int64) error {
	if err := f.fail("rerun"); err != nil {
		return err
	}
	f.record(Call{Op: "rerun", Repo: repo, RunID: runID})
	return nil
}

// RerunFailedJobs records a re-run of the failed jobs.
func (f *Client) RerunFailedJobs(ctx context.Context, repo model.Repo, runID int64) error {
	if err := f.fail("rerun_failed"); err != nil {
		return err
	}
	f.record(Call{Op: "rerun_failed", Repo: repo, RunID: runID})
	return nil
}

// CancelRun records a cancel.
func (f *Client) CancelRun(ctx context.Context, repo model.Repo, runID int64) error {
	if err := f.fail("cancel_run"); err != nil {
		return err
	}
	f.record(Call{Op: "cancel_run", Repo: repo, RunID: runID})
	return nil
}

// JobLogs serves JobLog.
func (f *Client) JobLogs(ctx context.Context, repo model.Repo, jobID int64) (string, error) {
	if err := f.fail("job_logs"); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.JobLog[jobID], nil
}

// MergePR records the merge and answers Merge.
func (f *Client) MergePR(ctx context.Context, repo model.Repo, number int, sha, title, method string) (ghapi.MergeResult, error) {
	if err := f.fail("merge"); err != nil {
		return ghapi.MergeResult{}, err
	}
	if method == "" {
		method = "merge"
	}
	f.record(Call{Op: "merge", Repo: repo, Number: number, SHA: sha, Title: title, Method: method})
	f.mu.Lock()
	defer f.mu.Unlock()
	res := f.Merge
	if res == (ghapi.MergeResult{}) {
		short := sha
		if len(short) > 3 {
			short = short[:3]
		}
		res = ghapi.MergeResult{SHA: "m3rge" + short, Merged: true}
	}
	return res, nil
}

// WaitingRuns is Runs[headSHA] filtered to Status "waiting".
func (f *Client) WaitingRuns(ctx context.Context, repo model.Repo, headSHA string) ([]model.WorkflowRun, error) {
	if err := f.fail("waiting_runs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []model.WorkflowRun
	for _, r := range f.Runs[headSHA] {
		if r.Status == "waiting" {
			out = append(out, r)
		}
	}
	return out, nil
}

// RepoWaitingRuns is RepoRuns[repo] filtered to Status "waiting", or
// RepoFail[repo].
func (f *Client) RepoWaitingRuns(ctx context.Context, repo model.Repo) ([]model.WorkflowRun, error) {
	if err := f.fail("repo_waiting_runs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.RepoFail[repo]; err != nil {
		return nil, err
	}
	var out []model.WorkflowRun
	for _, r := range f.RepoRuns[repo] {
		if r.Status == "waiting" {
			out = append(out, r)
		}
	}
	return out, nil
}

// WorkflowRuns is Runs[headSHA].
func (f *Client) WorkflowRuns(ctx context.Context, repo model.Repo, headSHA string) ([]model.WorkflowRun, error) {
	if err := f.fail("workflow_runs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.WorkflowRun(nil), f.Runs[headSHA]...), nil
}

// WorkflowHeadRuns is FileRuns["owner/name:file"], newest first, on
// headSHA when one is given (nothing under HeadIndexLag), one page of
// 100.
func (f *Client) WorkflowHeadRuns(ctx context.Context, repo model.Repo, file, headSHA string, page int) ([]model.WorkflowRun, error) {
	if err := f.fail("head_runs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if headSHA != "" && f.HeadIndexLag {
		return nil, nil
	}
	var out []model.WorkflowRun
	for _, r := range f.FileRuns[repo.String()+":"+file] {
		if headSHA == "" || r.HeadSHA == headSHA {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	lo := (max(1, page) - 1) * 100
	if lo >= len(out) {
		return nil, nil
	}
	return out[lo:min(len(out), lo+100)], nil
}

// WorkflowBranchRuns is FileRuns["owner/name:file"] whose HeadBranch is
// branch, newest first, one page of 100.
func (f *Client) WorkflowBranchRuns(ctx context.Context, repo model.Repo, file, branch string, page int) ([]model.WorkflowRun, error) {
	if err := f.fail("branch_runs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []model.WorkflowRun
	for _, r := range f.FileRuns[repo.String()+":"+file] {
		if r.HeadBranch == branch {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	lo := (max(1, page) - 1) * 100
	if lo >= len(out) {
		return nil, nil
	}
	return out[lo:min(len(out), lo+100)], nil
}

// WorkflowFileRuns is FileRuns["owner/name:file"] narrowed to the event
// and to runs created at or after since, newest first and at most one
// page of 50, as the real listing answers.
func (f *Client) WorkflowFileRuns(ctx context.Context, repo model.Repo, file, event string, since time.Time) ([]model.WorkflowRun, error) {
	if err := f.fail("file_runs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []model.WorkflowRun
	for _, r := range f.FileRuns[repo.String()+":"+file] {
		if event != "" && r.Event != event {
			continue
		}
		if !since.IsZero() && r.CreatedAt.Before(since) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > 50 {
		out = out[:50]
	}
	return out, nil
}

// RunJobs is Jobs[runID].
func (f *Client) RunJobs(ctx context.Context, repo model.Repo, runID int64) ([]model.WorkflowJob, error) {
	if err := f.fail("jobs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.WorkflowJob(nil), f.Jobs[runID]...), nil
}

// Deployments is the first of Deploys["owner/name@env"].
func (f *Client) Deployments(ctx context.Context, repo model.Repo, env string) ([]model.Deployment, error) {
	if err := f.fail("deployments"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.DeployFail[repo]; err != nil {
		return nil, err
	}
	list := f.Deploys[repo.String()+"@"+env]
	if len(list) > 1 {
		list = list[:1]
	}
	return append([]model.Deployment(nil), list...), nil
}

// DeploymentStatuses is the first of DeployStatuses[id].
func (f *Client) DeploymentStatuses(ctx context.Context, repo model.Repo, id int64) ([]model.DeploymentStatus, error) {
	if err := f.fail("deployment_statuses"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.DeployFail[repo]; err != nil {
		return nil, err
	}
	list := f.DeployStatuses[id]
	if len(list) > 1 {
		list = list[:1]
	}
	return append([]model.DeploymentStatus(nil), list...), nil
}

// PendingDeployments is Pending[runID].
func (f *Client) PendingDeployments(ctx context.Context, repo model.Repo, runID int64) ([]model.PendingDeployment, error) {
	if err := f.fail("pending"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.PendingDeployment(nil), f.Pending[runID]...), nil
}

// ApproveDeployments records the approval.
func (f *Client) ApproveDeployments(ctx context.Context, repo model.Repo, runID int64, envIDs []int64, comment string) error {
	if err := f.fail("approve_deployments"); err != nil {
		return err
	}
	f.record(Call{Op: "approve_deployments", Repo: repo, RunID: runID,
		EnvIDs: append([]int64(nil), envIDs...), Body: comment})
	return nil
}

// PRFiles serves Files.
func (f *Client) PRFiles(ctx context.Context, repo model.Repo, number int) ([]model.PRFile, error) {
	if err := f.fail("files"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.PRFile(nil), f.Files[model.Ident{Repo: repo, Number: number}]...), nil
}

// PRDiff serves Diffs.
func (f *Client) PRDiff(ctx context.Context, repo model.Repo, number int) (string, error) {
	if err := f.fail("diff"); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Diffs[model.Ident{Repo: repo, Number: number}], nil
}

// Compare serves Compares["base...head"].
func (f *Client) Compare(ctx context.Context, repo model.Repo, base, head string) (ghapi.CompareResult, error) {
	if err := f.fail("compare"); err != nil {
		return ghapi.CompareResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Compares[base+"..."+head], nil
}

// CompareCounts serves Compares["base...head"] as Compare does, its
// commits dropped. It counts (and fails) as the same "compare" read.
func (f *Client) CompareCounts(ctx context.Context, repo model.Repo, base, head string) (ghapi.CompareResult, error) {
	c, err := f.Compare(ctx, repo, base, head)
	c.Commits = nil
	return c, err
}

// MergedSince serves Sinces[repo], keeping only the PRs merged after
// since.
func (f *Client) MergedSince(ctx context.Context, repo model.Repo, first, stage string, since time.Time) (ghapi.Since, error) {
	if err := f.fail("since"); err != nil {
		return ghapi.Since{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.SinceAsked = append(f.SinceAsked, since)
	src := f.Sinces[repo]
	out := ghapi.Since{FirstTree: src.FirstTree, StageTree: src.StageTree}
	for _, p := range src.First {
		if p.MergedAt.After(since) {
			out.First = append(out.First, p)
		}
	}
	for _, p := range src.Stage {
		if p.MergedAt.After(since) {
			out.Stage = append(out.Stage, p)
		}
	}
	out.FirstCount, out.StageCount = len(out.First), len(out.Stage)
	return out, nil
}

// BranchRefs serves Branches[repo] under prefix.
func (f *Client) BranchRefs(ctx context.Context, repo model.Repo, prefix string) ([]string, error) {
	if err := f.fail("branch_refs"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, b := range f.Branches[repo] {
		if strings.HasPrefix(b, prefix) {
			out = append(out, b)
		}
	}
	return out, nil
}

// TagRefs serves Tags[repo] under prefix.
func (f *Client) TagRefs(ctx context.Context, repo model.Repo, prefix string) ([]string, error) {
	if err := f.fail("tags"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, t := range f.Tags[repo] {
		if len(t) >= len(prefix) && t[:len(prefix)] == prefix {
			out = append(out, t)
		}
	}
	return out, nil
}

// OrgRepos serves Orgs.
func (f *Client) OrgRepos(ctx context.Context, org string) ([]model.RepoListing, error) {
	if err := f.fail("org_repos"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.RepoListing(nil), f.Orgs[org]...), nil
}

// Environments serves Envs.
func (f *Client) Environments(ctx context.Context, repo model.Repo) ([]model.Environment, error) {
	if err := f.fail("environments"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.EnvReads++
	return append([]model.Environment(nil), f.Envs[repo]...), nil
}

// Rulesets serves RepoRulesets.
func (f *Client) Rulesets(ctx context.Context, repo model.Repo) ([]model.Ruleset, error) {
	if err := f.fail("rulesets"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.RulesetFail[repo]; err != nil {
		return nil, err
	}
	return append([]model.Ruleset(nil), f.RepoRulesets[repo]...), nil
}

// Fortress serves FortressData for the repos asked.
func (f *Client) Fortress(ctx context.Context, repos []model.Repo) (map[model.Repo]ghapi.FortressData, error) {
	if err := f.fail("fortress"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[model.Repo]ghapi.FortressData{}
	for _, r := range repos {
		if d, ok := f.FortressData[r]; ok {
			out[r] = d
		}
	}
	return out, nil
}

// ReleasePRs serves Releases for the repos asked; a repo missing from
// Releases gets an Err, like a repo the token can't see.
func (f *Client) ReleasePRs(ctx context.Context, repos []model.Repo, prodBranch, stageBranch string) (map[model.Repo]ghapi.ReleaseRepo, error) {
	if err := f.fail("releases"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[model.Repo]ghapi.ReleaseRepo{}
	for _, r := range repos {
		rr, ok := f.Releases[r]
		if !ok {
			rr = ghapi.ReleaseRepo{Err: &ghapi.Error{Message: "repository not visible to this token: not found"}}
		}
		for _, p := range rr.PRs {
			if p.Repo.IsZero() {
				p.Repo = r
			}
		}
		out[r] = rr
	}
	return out, nil
}

// FileContents serves FileData; the sha is derived from the bytes.
func (f *Client) FileContents(ctx context.Context, repo model.Repo, path, ref string) ([]byte, string, error) {
	if err := f.fail("contents"); err != nil {
		return nil, "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Reads != nil {
		f.Reads["contents"]++
	}
	// "owner/name@ref:path" answers for that ref alone, before the
	// ref-less key (a test can tell a read of the wrong branch)
	data, ok := f.FileData[repo.String()+"@"+ref+":"+path]
	if !ok {
		data, ok = f.FileData[repo.String()+":"+path]
	}
	if !ok {
		return nil, "", &ghapi.Error{Method: "GET", URL: repo.String() + "/contents/" + path, Status: 404, Message: "Not Found"}
	}
	// the sha is git's blob id, as GitHub's contents API reports it
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return append([]byte(nil), data...), hex.EncodeToString(h.Sum(nil)), nil
}

// DirFiles serves the names of the FileData entries directly under
// path; none is a 404.
func (f *Client) DirFiles(ctx context.Context, repo model.Repo, path string) ([]string, error) {
	if err := f.fail("dir"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	prefix := repo.String() + ":" + strings.Trim(path, "/") + "/"
	var out []string
	for k := range f.FileData {
		if rest, ok := strings.CutPrefix(k, prefix); ok && rest != "" && !strings.Contains(rest, "/") {
			out = append(out, rest)
		}
	}
	if len(out) == 0 {
		return nil, &ghapi.Error{Method: "GET", URL: repo.String() + "/contents/" + path, Status: 404, Message: "Not Found"}
	}
	sort.Strings(out)
	return out, nil
}

// ---- promotion ----

// PromoteSearch serves the field of Promote[repo] that q.Kind names, for
// each repo asked, a merged PR only when it merged at or after q.Since
// (on its day, unless Exact). One read per call (op "promote_prs");
// PromoteAsked records the queries. With PromoteCap set, a search of
// several repos serves at most PromoteCap PRs of a repo and names the
// repos it cut short in Short, as a search past GitHub's cap does.
// PromoteFail fails a one-repo search of a repo; PromoteNotes is the
// note a one-repo search of a repo carries.
func (f *Client) PromoteSearch(ctx context.Context, q ghapi.PromoteQuery) (ghapi.PromoteFound, error) {
	if err := f.fail("promote_prs"); err != nil {
		return ghapi.PromoteFound{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.PromoteAsked = append(f.PromoteAsked, q)
	if len(q.Repos) == 1 {
		if err := f.PromoteFail[q.Repos[0]]; err != nil {
			return ghapi.PromoteFound{}, err
		}
	}
	since := q.Since
	if !q.Exact {
		since = time.Date(since.Year(), since.Month(), since.Day(), 0, 0, 0, 0, time.UTC)
	}
	out := ghapi.PromoteFound{PRs: map[model.Repo][]*model.PR{}, Notes: map[model.Repo][]string{}}
	for _, r := range q.Repos {
		set := f.Promote[r]
		var prs []*model.PR
		switch q.Kind {
		case "first":
			prs = set.FirstMerged
		case "stage":
			prs = set.StageMerged
		case "prod":
			prs = set.ProdMerged
		default:
			prs = set.StageOpen
		}
		n := 0
		for _, p := range prs {
			if !q.Open && p.MergedAt != nil && p.MergedAt.Before(since) {
				continue
			}
			n++
			if f.PromoteCap > 0 && len(q.Repos) > 1 && n > f.PromoteCap {
				continue
			}
			out.PRs[r] = append(out.PRs[r], p)
		}
		if f.PromoteCap > 0 && len(q.Repos) > 1 && n > f.PromoteCap {
			out.Short = append(out.Short, r)
		}
		if note := f.PromoteNotes[r]; note != "" && len(q.Repos) == 1 {
			out.Notes[r] = append(out.Notes[r], note)
		}
	}
	return out, nil
}

// PRCommits serves Commits[repo#number].
func (f *Client) PRCommits(ctx context.Context, repo model.Repo, number int) ([]ghapi.CompareCommit, error) {
	if err := f.fail("pr_commits"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ghapi.CompareCommit(nil), f.Commits[model.Ident{Repo: repo, Number: number}]...), nil
}

// IsAncestor serves Ancestors["a..b"]; a == b is always true.
func (f *Client) IsAncestor(ctx context.Context, repo model.Repo, a, b string) (bool, error) {
	if err := f.fail("is_ancestor"); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return a == b || f.Ancestors[a+".."+b], nil
}

// CommitChange serves Changes[sha].
func (f *Client) CommitChange(ctx context.Context, repo model.Repo, sha string) (model.CommitChange, error) {
	if err := f.fail("commit_change"); err != nil {
		return model.CommitChange{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.Changes[sha]
	if !ok {
		return c, &ghapi.Error{Status: 404, Message: "no commit " + sha}
	}
	return c, nil
}

// BlobAt serves BlobSHAs["ref:path"].
func (f *Client) BlobAt(ctx context.Context, repo model.Repo, path, ref string) (string, bool, error) {
	if err := f.fail("blob_at"); err != nil {
		return "", false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	sha, ok := f.BlobSHAs[ref+":"+path]
	return sha, ok, nil
}

// BlobOids serves BlobSHAs[expression] ("<rev>:<path>", the key BlobAt
// reads); an expression not there names nothing ("").
func (f *Client) BlobOids(ctx context.Context, repo model.Repo, exprs []string) (map[string]string, error) {
	if err := f.fail("blob_oids"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]string, len(exprs))
	for _, e := range exprs {
		out[e] = f.BlobSHAs[e]
	}
	return out, nil
}

// BlobBase64 serves BlobData[sha].
func (f *Client) BlobBase64(ctx context.Context, repo model.Repo, sha string) (string, error) {
	if err := f.fail("blob"); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.BlobData[sha]
	if !ok {
		return "", &ghapi.Error{Status: 404, Message: "no blob " + sha}
	}
	return d, nil
}

// BranchHead serves Heads["owner/name@branch"].
func (f *Client) BranchHead(ctx context.Context, repo model.Repo, branch string) (string, error) {
	if err := f.fail("branch_head"); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h, ok := f.Heads[repo.String()+"@"+branch]
	if !ok {
		return "", &ghapi.Error{Status: 404, Message: "no branch " + branch}
	}
	return h, nil
}

// CreateBranch records the call and sets the branch's head; an existing
// branch is a 422, as on GitHub.
func (f *Client) CreateBranch(ctx context.Context, repo model.Repo, branch, sha string) error {
	if err := f.fail("create_branch"); err != nil {
		return err
	}
	f.mu.Lock()
	key := repo.String() + "@" + branch
	if _, ok := f.Heads[key]; ok {
		f.mu.Unlock()
		return &ghapi.Error{Status: 422, Message: "Reference already exists"}
	}
	if f.Heads == nil {
		f.Heads = map[string]string{}
	}
	f.Heads[key] = sha
	f.recordLocked(Call{Op: "create_branch", Repo: repo, Ref: branch, SHA: sha})
	f.mu.Unlock()
	return nil
}

// DeleteRef records the call (and forgets a branch's head).
func (f *Client) DeleteRef(ctx context.Context, repo model.Repo, ref string) error {
	if err := f.fail("delete_ref"); err != nil {
		return err
	}
	f.mu.Lock()
	if b, ok := strings.CutPrefix(ref, "heads/"); ok {
		delete(f.Heads, repo.String()+"@"+b)
	}
	f.recordLocked(Call{Op: "delete_ref", Repo: repo, Ref: ref})
	f.mu.Unlock()
	return nil
}

// CommitOnBranch records the call; the branch must be at expectedHead.
func (f *Client) CommitOnBranch(ctx context.Context, repo model.Repo, branch, expectedHead, headline, body string, adds []model.FileAdd, dels []string) (string, error) {
	if err := f.fail("commit_on_branch"); err != nil {
		return "", err
	}
	f.mu.Lock()
	key := repo.String() + "@" + branch
	if f.Heads[key] != expectedHead {
		f.mu.Unlock()
		return "", fmt.Errorf("createCommitOnBranch: expected head %s, branch is at %s", expectedHead, f.Heads[key])
	}
	var names []string
	for _, a := range adds {
		names = append(names, "+"+a.Path)
	}
	for _, d := range dels {
		names = append(names, "-"+d)
	}
	oid := fmt.Sprintf("c0mmit%d", len(f.Calls))
	f.Heads[key] = oid
	f.recordLocked(Call{Op: "commit_on_branch", Repo: repo, Ref: branch, SHA: expectedHead, Title: headline, Body: body, Names: names})
	f.mu.Unlock()
	return oid, nil
}

// CreatePR records the call and hands back NextPR (900 when unset).
func (f *Client) CreatePR(ctx context.Context, repo model.Repo, base, head, title, body string) (int, error) {
	if err := f.fail("create_pr"); err != nil {
		return 0, err
	}
	f.mu.Lock()
	n := f.NextPR
	if n == 0 {
		n = 900
	}
	f.recordLocked(Call{Op: "create_pr", Repo: repo, Number: n, Ref: head, Event: base, Title: title, Body: body})
	f.mu.Unlock()
	return n, nil
}

// CreateTag records the call and adds the tag to Tags.
func (f *Client) CreateTag(ctx context.Context, repo model.Repo, name, message, sha string) error {
	if err := f.fail("create_tag"); err != nil {
		return err
	}
	f.mu.Lock()
	if f.Tags == nil {
		f.Tags = map[model.Repo][]string{}
	}
	f.Tags[repo] = append(f.Tags[repo], name)
	f.recordLocked(Call{Op: "create_tag", Repo: repo, Ref: name, SHA: sha, Body: message})
	f.mu.Unlock()
	return nil
}

// ListOpenInto serves the OpenInto PRs in repos into base.
func (f *Client) ListOpenInto(ctx context.Context, repos []model.Repo, base string) (ghapi.ListResult, error) {
	if err := f.fail("open_into"); err != nil {
		return ghapi.ListResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	want := map[model.Repo]bool{}
	for _, r := range repos {
		want[r] = true
	}
	var out ghapi.ListResult
	for _, p := range f.OpenInto {
		if want[p.Repo] && p.BaseRefName == base && !p.IsDraft {
			out.PRs = append(out.PRs, p)
		}
	}
	return out, nil
}
