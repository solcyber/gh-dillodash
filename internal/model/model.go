// Package model holds the GitHub data as the dashboard sees it: pull
// requests, issues, comments, reviews and check contexts, each tagged
// with the repository it came from. Workflows attach their own state to
// an item through Ext, keyed by workflow name, so the core never imports
// a workflow package.
package model

import (
	"fmt"
	"strings"
	"time"
)

// Repo is an "owner/name" pair.
type Repo struct {
	Owner string
	Name  string
}

// ParseRepo splits "owner/name"; ok is false for anything else.
func ParseRepo(s string) (r Repo, ok bool) {
	s = strings.TrimSpace(s)
	i := strings.IndexByte(s, '/')
	if i <= 0 || i == len(s)-1 || strings.Count(s, "/") != 1 {
		return Repo{}, false
	}
	return Repo{Owner: s[:i], Name: s[i+1:]}, true
}

// String is "owner/name".
func (r Repo) String() string { return r.Owner + "/" + r.Name }

// IsZero reports an unset repo.
func (r Repo) IsZero() bool { return r.Owner == "" && r.Name == "" }

// Actor is a GitHub login.
type Actor struct {
	Login string `json:"login"`
	Name  string `json:"name,omitempty"`
	// Type is the GraphQL __typename where a query asks for it: "Bot" for
	// a GitHub App (dependabot), "User" for an account.
	Type string `json:"__typename,omitempty"`
}

// IsApp reports a GitHub App author (where the query read the type).
func (a Actor) IsApp() bool { return a.Type == "Bot" }

// Label is a label name.
type Label struct {
	Name string `json:"name"`
}

// Labels is a GraphQL label connection.
type Labels struct {
	Nodes []Label `json:"nodes"`
}

// Names lists the label names.
func (l Labels) Names() []string {
	out := make([]string, 0, len(l.Nodes))
	for _, n := range l.Nodes {
		out = append(out, n.Name)
	}
	return out
}

// Has reports whether a label is present (exact match).
func (l Labels) Has(name string) bool {
	for _, n := range l.Nodes {
		if n.Name == name {
			return true
		}
	}
	return false
}

// Comment is an issue or PR comment.
type Comment struct {
	// ID is the comment's database id (what a REST call or a dispatch
	// payload names it by); 0 when the query did not read it.
	ID        int64     `json:"databaseId"`
	Author    Actor     `json:"author"`
	CreatedAt time.Time `json:"createdAt"`
	Body      string    `json:"body"`
}

// Comments is a comment connection.
type Comments struct {
	TotalCount int       `json:"totalCount"`
	Nodes      []Comment `json:"nodes"`
}

// Review is a PR review.
type Review struct {
	// ID is the review's database id (what a dismissal names); 0 when
	// the query did not read it.
	ID          int64     `json:"databaseId"`
	Author      Actor     `json:"author"`
	State       string    `json:"state"`
	SubmittedAt time.Time `json:"submittedAt"`
	Body        string    `json:"body"`
	// Commit is the commit the review was submitted on; nil when the
	// query did not read it.
	Commit *ReviewCommit `json:"commit"`
}

// ReviewCommit is a review's commit { oid }.
type ReviewCommit struct {
	Oid string `json:"oid"`
}

// CommitOid is the review's commit sha ("" when unknown).
func (r Review) CommitOid() string {
	if r.Commit == nil {
		return ""
	}
	return r.Commit.Oid
}

// Reviews is a review connection.
type Reviews struct {
	TotalCount int      `json:"totalCount"`
	Nodes      []Review `json:"nodes"`
}

// CheckContext is one entry of a commit's status-check rollup: either a
// CheckRun (Name/Status/Conclusion) or a StatusContext (Context/State/
// Description), told apart by Typename.
type CheckContext struct {
	Typename    string `json:"__typename"`
	Name        string `json:"name,omitempty"`
	Status      string `json:"status,omitempty"`
	Conclusion  string `json:"conclusion,omitempty"`
	Context     string `json:"context,omitempty"`
	State       string `json:"state,omitempty"`
	Description string `json:"description,omitempty"`
	// StartedAt and Suite are a CheckRun's start and the workflow its
	// suite ran (empty for a check no workflow made): a canceled run
	// gives way only to a sibling of the same workflow and check.
	StartedAt time.Time   `json:"startedAt,omitempty"`
	Suite     *CheckSuite `json:"checkSuite,omitempty"`
}

// CheckSuite is the suite a CheckRun belongs to: the workflow run that
// made it, when a workflow did.
type CheckSuite struct {
	WorkflowRun *SuiteRun `json:"workflowRun"`
}

// SuiteRun is a check suite's workflow run, by its workflow's name.
type SuiteRun struct {
	Workflow struct {
		Name string `json:"name"`
	} `json:"workflow"`
}

// WorkflowName is the workflow a CheckRun's suite ran, or "".
func (c CheckContext) WorkflowName() string {
	if c.Suite == nil || c.Suite.WorkflowRun == nil {
		return ""
	}
	return c.Suite.WorkflowRun.Workflow.Name
}

// Rollup is a commit's statusCheckRollup.
type Rollup struct {
	State    string `json:"state"`
	Contexts struct {
		TotalCount int            `json:"totalCount"`
		Nodes      []CheckContext `json:"nodes"`
	} `json:"contexts"`
}

// Commit is the last commit of a PR as the list query reads it.
type Commit struct {
	// Oid is read only where a query asks for it (a release's head).
	Oid           string    `json:"oid"`
	CommittedDate time.Time `json:"committedDate"`
	Rollup        *Rollup   `json:"statusCheckRollup"`
	// Landed are the PRs this commit is the merge of, where a query
	// asks for them: for a release head pinned on a staging commit, the
	// staging PR that made it.
	Landed struct {
		Nodes []LandedPR `json:"nodes"`
	} `json:"associatedPullRequests"`
}

// LandedPR is a PR a commit belongs to: its base, when it merged, and
// its merge commit.
type LandedPR struct {
	Number      int          `json:"number"`
	BaseRefName string       `json:"baseRefName"`
	MergedAt    *time.Time   `json:"mergedAt"`
	MergeCommit *MergeCommit `json:"mergeCommit"`
}

type commitNode struct {
	Commit Commit `json:"commit"`
}

// Commits is the commits(last: 1) connection.
type Commits struct {
	Nodes []commitNode `json:"nodes"`
}

// Last is the newest commit, or nil.
func (c Commits) Last() *Commit {
	if len(c.Nodes) == 0 {
		return nil
	}
	return &c.Nodes[0].Commit
}

// OpinionatedReviews is latestOpinionatedReviews.
type OpinionatedReviews struct {
	Nodes []Review `json:"nodes"`
}

// ReviewRequests is reviewRequests { totalCount }: the review requests
// still pending (a person or team asked, no review from them since).
type ReviewRequests struct {
	TotalCount int `json:"totalCount"`
}

// MergeCommit is mergeCommit { oid }.
type MergeCommit struct {
	Oid string `json:"oid"`
}

// AutoMerge is a PR's armed auto-merge: GitHub merges it once its
// requirements are met.
type AutoMerge struct {
	EnabledAt time.Time `json:"enabledAt"`
}

// PR is a pull request as the list, detail and release queries return it.
// Fields the list query does not fetch stay zero until the detail loads.
type PR struct {
	Repo Repo `json:"-"`

	Number           int          `json:"number"`
	Title            string       `json:"title"`
	Body             string       `json:"body"`
	IsDraft          bool         `json:"isDraft"`
	ReviewDecision   string       `json:"reviewDecision"`
	State            string       `json:"state"`
	UpdatedAt        time.Time    `json:"updatedAt"`
	CreatedAt        time.Time    `json:"createdAt"`
	MergedAt         *time.Time   `json:"mergedAt"`
	HeadRefName      string       `json:"headRefName"`
	HeadRefOid       string       `json:"headRefOid"`
	BaseRefName      string       `json:"baseRefName"`
	Additions        int          `json:"additions"`
	Deletions        int          `json:"deletions"`
	ChangedFiles     int          `json:"changedFiles"`
	MergeStateStatus string       `json:"mergeStateStatus"`
	Mergeable        string       `json:"mergeable"`
	MergeCommit      *MergeCommit `json:"mergeCommit"`
	// AutoMerge is set while auto-merge is armed on the PR.
	AutoMerge *AutoMerge         `json:"autoMergeRequest"`
	Author    Actor              `json:"author"`
	Labels    Labels             `json:"labels"`
	Opinions  OpinionatedReviews `json:"latestOpinionatedReviews"`
	// LatestReviews is latestReviews: each reviewer's newest review,
	// DISMISSED ones included (latestOpinionatedReviews leaves those out).
	LatestReviews OpinionatedReviews `json:"latestReviews"`
	// ReviewRequests counts the pending review requests (list and
	// detail queries; zero from the release query, which doesn't read it).
	ReviewRequests *ReviewRequests `json:"reviewRequests"`
	Commits        Commits         `json:"commits"`
	Comments       Comments        `json:"comments"`
	Reviews        Reviews         `json:"reviews"`

	// ApprovalAhead is how many commits the head is ahead of a stale
	// approval's commit (a compare call fills it; 0 = not known).
	ApprovalAhead int `json:"-"`
	// BlockedWhy is what a blocked PR waits for (BlockedWhy, from the
	// base branch's rules); "" when it is not blocked or nothing is known.
	BlockedWhy string `json:"-"`
	// BlockedRunningSince is set when all a blocked PR waits for is
	// required checks still running: the earliest start among them
	// (BlockedState); zero otherwise.
	BlockedRunningSince time.Time `json:"-"`
	// ReadInPart is set when GitHub answered for this PR in part (its
	// full node came back null with an error): the row stands on its
	// basic fields, without CI, reviews or merge state, and this is the
	// error GitHub gave. "" for a PR read whole.
	ReadInPart string `json:"-"`

	// Ext carries per-workflow annotations, keyed by workflow name.
	Ext map[string]any `json:"-"`
}

// Issue is an issue as the list and detail queries return it.
type Issue struct {
	Repo Repo `json:"-"`

	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	State     string    `json:"state"`
	UpdatedAt time.Time `json:"updatedAt"`
	CreatedAt time.Time `json:"createdAt"`
	Author    Actor     `json:"author"`
	Labels    Labels    `json:"labels"`
	Assignees struct {
		Nodes []Actor `json:"nodes"`
	} `json:"assignees"`
	Comments Comments `json:"comments"`
}

// Ident identifies a row across refreshes: (repo, number). The repo
// carries its owner, so acme/api#5 and beta/api#5 are different rows.
type Ident struct {
	Repo   Repo
	Number int
}

// String is "owner/name#N".
func (id Ident) String() string { return fmt.Sprintf("%s#%d", id.Repo, id.Number) }

// Ident is the PR's row identity.
func (p *PR) Ident() Ident { return Ident{p.Repo, p.Number} }

// Ident is the issue's row identity.
func (i *Issue) Ident() Ident { return Ident{i.Repo, i.Number} }

// ShortSHA is the first seven characters of a commit SHA, the length
// GitHub shows; "?" for an empty one.
func ShortSHA(sha string) string {
	if sha == "" {
		return "?"
	}
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// Ref is "#N" with one repo configured, "repo#N" with several.
func Ref(repo Repo, number int, multi bool) string {
	if multi {
		return fmt.Sprintf("%s#%d", repo.Name, number)
	}
	return fmt.Sprintf("#%d", number)
}

// HeadCommit is the PR's newest commit, or nil.
func (p *PR) HeadCommit() *Commit { return p.Commits.Last() }

// Get reads a workflow annotation.
func (p *PR) Get(key string) any {
	if p.Ext == nil {
		return nil
	}
	return p.Ext[key]
}

// SetShared writes an annotation on a PR other goroutines may be reading
// (a row on screen, a workflow's last-good copy): it swaps in a new map
// rather than writing the shared one, since a Go map written while it
// is read aborts the process. The caller holds the lock that guards the
// PR value itself.
func (p *PR) SetShared(key string, v any) {
	ext := make(map[string]any, len(p.Ext)+1)
	for k, x := range p.Ext {
		ext[k] = x
	}
	ext[key] = v
	p.Ext = ext
}

// Set writes a workflow annotation.
func (p *PR) Set(key string, v any) {
	if p.Ext == nil {
		p.Ext = map[string]any{}
	}
	p.Ext[key] = v
}

// MyReviewState is the viewer's latest opinionated review state ("" when
// none), compared case-insensitively by login.
func (p *PR) MyReviewState(me string) string {
	for _, r := range p.Opinions.Nodes {
		if strings.EqualFold(r.Author.Login, me) {
			return r.State
		}
	}
	return ""
}

// MyApprovalStands reports an approving review of mine that covers the
// PR's head. An approval on an older commit is stale: the head moved
// after it and I have not seen the change. When either sha is unknown
// (a query that did not read it) the approval is taken to stand.
func (p *PR) MyApprovalStands(me string) bool {
	if me == "" {
		return false
	}
	for _, r := range p.Opinions.Nodes {
		if strings.EqualFold(r.Author.Login, me) {
			return r.State == "APPROVED" && !ShaMoved(r.CommitOid(), p.HeadRefOid)
		}
	}
	return false
}

// ShaMoved reports two shas that name different commits. Either side
// empty can't be told (false); a short sha matches as a prefix.
func ShaMoved(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	return !strings.HasPrefix(b, a)
}

// RateLimit is GraphQL's rateLimit {} block.
type RateLimit struct {
	Limit     int       `json:"limit"`
	Remaining int       `json:"remaining"`
	ResetAt   time.Time `json:"resetAt"`
	Cost      int       `json:"cost"` // what the query that read it was charged
}

// WorkflowRun is the subset of an Actions run the dashboard reads.
type WorkflowRun struct {
	ID int64 `json:"id"`
	// RunNumber is the run's number in its workflow, the "#N" the
	// Actions page shows (the ID is the number in the run's URL).
	RunNumber  int       `json:"run_number"`
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	HeadSHA    string    `json:"head_sha"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	HTMLURL    string    `json:"html_url"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	// RunStartedAt is when the latest attempt started (a re-run resets
	// it; CreatedAt keeps the first attempt's time).
	RunStartedAt time.Time `json:"run_started_at"`
	RunAttempt   int       `json:"run_attempt"`
	Event        string    `json:"event"`
	// DisplayTitle is the run's title as the Actions page shows it (a
	// workflow's run-name, else the commit headline).
	DisplayTitle string `json:"display_title"`
	// HeadBranch is the branch the run ran on (a dispatch's ref).
	HeadBranch string `json:"head_branch"`
	// Actor is who started the run: the dispatcher of a workflow_dispatch,
	// the pusher of a push. A re-run keeps it (GitHub's triggering_actor
	// names who re-ran it; the dashboard does not read that one).
	Actor Actor `json:"actor"`
	// PullRequests is the PRs whose head the run ran on, as GitHub lists
	// them (a pull_request run; usually empty for a push or a dispatch).
	PullRequests []RunPR `json:"pull_requests"`
	// HeadRepository is the repo the run's head commit came from: another
	// repo for a pull request from a fork.
	HeadRepository RunRepo `json:"head_repository"`
}

// RunRepo is the repo a workflow run names ("owner/name").
type RunRepo struct {
	FullName string `json:"full_name"`
}

// RunPR is a PR a workflow run lists: its number is all the rows use.
type RunPR struct {
	Number int `json:"number"`
}

// WorkflowJob is one job of an Actions run with its steps, as
// GET /actions/runs/{id}/jobs returns them (the latest attempt).
type WorkflowJob struct {
	ID          int64          `json:"id"`
	RunID       int64          `json:"run_id"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`     // queued, in_progress, completed, waiting
	Conclusion  string         `json:"conclusion"` // success, failure, cancelled, skipped, ...
	RunAttempt  int            `json:"run_attempt"`
	StartedAt   time.Time      `json:"started_at"`
	CompletedAt time.Time      `json:"completed_at"` // zero while the job runs
	Steps       []WorkflowStep `json:"steps"`
	// CreatedAt is when the job was queued.
	CreatedAt time.Time `json:"created_at"`
	// Labels are the runner labels the job asks for (runs-on).
	Labels []string `json:"labels"`
	// RunnerName is the runner that picked the job up: "" while none has.
	RunnerName string `json:"runner_name"`
	// RunnerGroupName is the runner group, when GitHub reports one.
	RunnerGroupName string `json:"runner_group_name"`
}

// WorkflowStep is one step of a job: its name as the workflow file
// names it, and when it ran.
type WorkflowStep struct {
	Number      int       `json:"number"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"` // zero until the step ends
}

// PendingDeployment is one environment a run waits on.
type PendingDeployment struct {
	Environment struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"environment"`
	CurrentUserCanApprove bool `json:"current_user_can_approve"`
	// Reviewers are the environment's required reviewers: who can approve.
	Reviewers []DeploymentReviewer `json:"reviewers"`
}

// Deployment is one GitHub deployment (REST: repos/{o}/{r}/deployments):
// what was deployed (ref, sha) to which environment, and when.
type Deployment struct {
	ID          int64     `json:"id"`
	Ref         string    `json:"ref"`
	SHA         string    `json:"sha"`
	Environment string    `json:"environment"`
	Description string    `json:"description"`
	Creator     Actor     `json:"creator"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// DeploymentStatus is one status of a deployment (newest first from
// GitHub): its state (error, failure, inactive, in_progress, queued,
// pending, success, waiting), the description, and the links it gave.
type DeploymentStatus struct {
	State          string    `json:"state"`
	Description    string    `json:"description"`
	EnvironmentURL string    `json:"environment_url"`
	LogURL         string    `json:"log_url"`
	TargetURL      string    `json:"target_url"`
	CreatedAt      time.Time `json:"created_at"`
}

// DeploymentReviewer is one required reviewer of an environment: a user
// (Type "User", Login) or a team (Type "Team", Slug).
type DeploymentReviewer struct {
	Type     string `json:"type"`
	Reviewer struct {
		Login string `json:"login"`
		Slug  string `json:"slug"`
	} `json:"reviewer"`
}

// Name is the reviewer as a person reads it: the login, or "team <slug>".
func (r DeploymentReviewer) Name() string {
	if r.Type == "Team" || (r.Reviewer.Login == "" && r.Reviewer.Slug != "") {
		return "team " + r.Reviewer.Slug
	}
	return r.Reviewer.Login
}

// PRFile is one changed file of a PR.
type PRFile struct {
	Filename  string `json:"filename"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch"`
}

// RepoListing is an org repo as org_repos returns it.
type RepoListing struct {
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

// Environment is a repo's deployment environment as the environments
// listing gives it: its name and protection rules.
type Environment struct {
	Name            string `json:"name"`
	ProtectionRules []struct {
		Type      string               `json:"type"`
		Reviewers []DeploymentReviewer `json:"reviewers"`
	} `json:"protection_rules"`
}

// Gated reports an environment a deployment waits on a person for: it
// has required reviewers.
func (e Environment) Gated() bool {
	for _, r := range e.ProtectionRules {
		if r.Type == "required_reviewers" && len(r.Reviewers) > 0 {
			return true
		}
	}
	return false
}

// Ruleset is a repo ruleset summary.
type Ruleset struct {
	Name string `json:"name"`
}

// NewCommits builds a commits(last: 1) connection around one commit
// (fixtures and tests).
func NewCommits(c Commit) Commits {
	return Commits{Nodes: []commitNode{{Commit: c}}}
}
