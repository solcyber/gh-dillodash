// Package ghapi is the dashboard's GitHub API layer: REST and GraphQL
// through go-gh's authenticated HTTP client, every failure as an *Error
// that knows whether GitHub asked us to back off, and a Client interface
// the UI can take a fake of.
package ghapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/auth"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// defaultTimeout bounds every request.
const defaultTimeout = 10 * time.Second

// ListResult is one repo's share of ListOpen.
type ListResult struct {
	PRs    []*model.PR
	Issues []*model.Issue
	// Permission is the token's repository permission as GraphQL's
	// viewerPermission reports it (READ, TRIAGE, WRITE, MAINTAIN,
	// ADMIN), "" when it did not say (fine-grained tokens report the
	// grant, not a role, and some say nothing). config check reads it.
	Permission string
	// Notes are warnings for the warn line: issues hidden by the token's
	// permissions, or more open than one page shows.
	Notes []string
	// Capped: a search matched more PRs than its page holds (some were
	// not read). Partial: one of a request's searches failed while the
	// others answered (its PRs were not read).
	Capped  bool
	Partial bool
	// Err is set when the repo itself was not visible (a typo, or a
	// fine-grained PAT still pending org approval).
	Err error
}

// CanWrite says whether a viewerPermission role can review, comment and
// merge: WRITE and above. TRIAGE can label and assign but not approve.
func CanWrite(permission string) bool {
	switch permission {
	case "WRITE", "MAINTAIN", "ADMIN":
		return true
	}
	return false
}

// MergeResult is PUT /pulls/N/merge's answer.
type MergeResult struct {
	SHA     string `json:"sha"`
	Merged  bool   `json:"merged"`
	Message string `json:"message"`
}

// CompareCommit is one commit of a compare.
type CompareCommit struct {
	SHA     string
	Message string
	// Parents are the parent shas (first parent first).
	Parents []string
}

// CompareResult is REST compare base...head (the first page, up to 250
// commits).
type CompareResult struct {
	AheadBy      int
	BehindBy     int
	TotalCommits int
	Commits      []CompareCommit
	// BaseSHA is the base's tip as the compare read it; MergeBaseSHA the
	// two tips' merge base ("" when not read).
	BaseSHA, MergeBaseSHA string
}

// HeadSHA is the head's tip as the compare read it, when the compare
// shows it: the merge base when the head is not ahead (its tip is on the
// base's history), else the one listed commit no other listed commit
// has as a parent, when every commit ahead is listed. "" otherwise.
func (c CompareResult) HeadSHA() string {
	if c.AheadBy == 0 {
		return c.MergeBaseSHA
	}
	if c.AheadBy > len(c.Commits) {
		return ""
	}
	parent := make(map[string]bool, len(c.Commits))
	for _, cm := range c.Commits {
		for _, p := range cm.Parents {
			parent[p] = true
		}
	}
	tip := ""
	for _, cm := range c.Commits {
		if parent[cm.SHA] {
			continue
		}
		if tip != "" {
			return "" // two tips: not a history GitHub lists
		}
		tip = cm.SHA
	}
	return tip
}

// FortressBranch is a branch with its tip's commit date.
type FortressBranch struct {
	Name          string
	CommittedDate time.Time
}

// FortressCommit is one default-branch commit.
type FortressCommit struct {
	Oid             string
	MessageHeadline string
	CommittedDate   time.Time
}

// FortressData is a repo's fortress-map slice: newest branches, the
// default branch's recent history, and the open PRs.
type FortressData struct {
	Branches    []FortressBranch
	BranchTotal int
	Default     string
	Commits     []FortressCommit
	OpenPRs     []*model.PR
}

// ReleaseRepo is one repo's release state: its open and recently merged
// PRs into the production branch, the branch tips, and Err for a repo
// that could not be read (anything but a rate limit, which fails the
// whole call).
type ReleaseRepo struct {
	Name     string
	PRs      []*model.PR
	ProdOid  string
	StageOid string
	Archived bool
	// Unlisted is how many open PRs into production one query did not
	// return (the oldest-updated beyond the first 50): said, not hidden.
	Unlisted int
	// Unreadable is each PR into production GitHub would not answer
	// for, even by its plain fields: not listed, so the refresh says so.
	// (A PR it answered for in part lists, marked model.PR.ReadInPart.)
	Unreadable []Unread
	Err        error
}

// Unread is a PR GitHub would not answer for: its number (0 when not
// even that came back) and GitHub's error.
type Unread struct {
	Number int
	Why    string
}

// Client is every GitHub operation the dashboard performs.
type Client interface {
	// Whoami is the token's login.
	Whoami(ctx context.Context) (string, error)
	// TeamMember reports whether login is an active member of org/team.
	// Readable is false when the token cannot read the team (a
	// fine-grained token without the organization's Members read):
	// then Member says nothing.
	TeamMember(ctx context.Context, org, team, login string) (TeamMembership, error)
	// ListOpen reads every repo's open PRs and issues, one aliased
	// GraphQL request per chunk of four repos, a few in flight at once;
	// a repo too heavy for one request is read in parts. A repo the
	// token cannot see, or a chunk that fails, gets a ListResult.Err;
	// the call itself fails only on a rate limit or when every chunk
	// failed.
	ListOpen(ctx context.Context, repos []model.Repo) (map[model.Repo]ListResult, error)
	// ListRequested reads the open PRs of repos (`[reviews]
	// requested_repos`) whose review is requested from me, that I
	// reviewed, or that I opened: PRs only, de-duped. A failed search is
	// a note; the call fails only when the request does.
	ListRequested(ctx context.Context, repos []model.Repo) (ListResult, error)
	// ListRequestedOrgs is ListRequested across whole organizations
	// (`[reviews] requested_orgs`), leaving out the skip repos.
	ListRequestedOrgs(ctx context.Context, orgs []string, skip []model.Repo) (ListResult, error)
	// ListOpenInto reads every open, non-draft PR into base in repos
	// (promote's first_tier_reviews = "open"): PRs only, de-duped.
	ListOpenInto(ctx context.Context, repos []model.Repo, base string) (ListResult, error)
	// LastRate is the GraphQL budget from the latest list-shaped query.
	LastRate() *model.RateLimit

	PRDetail(ctx context.Context, repo model.Repo, number int) (*model.PR, error)
	// PRHead is a PR's head commit, state and base branch only: the
	// cheap read the guards make right before a post.
	PRHead(ctx context.Context, repo model.Repo, number int) (oid, state, base string, err error)
	IssueDetail(ctx context.Context, repo model.Repo, number int) (*model.Issue, error)
	// FindNumber says what #number is in each repo (FoundPR, FoundIssue,
	// or "" for nothing), one aliased request for them all; a repo the
	// token cannot see is left out of the map.
	FindNumber(ctx context.Context, repos []model.Repo, number int) (map[model.Repo]string, error)
	AssignableUsers(ctx context.Context, repo model.Repo) ([]model.Actor, error)
	PRComments(ctx context.Context, repo model.Repo, number int) ([]model.Comment, error)
	// IssuesWithLabel is the open issues carrying label (newest first,
	// at most first), each with its last 100 comments.
	IssuesWithLabel(ctx context.Context, repo model.Repo, label string, first int) ([]*model.Issue, error)
	// IssueBodiesWithLabel is IssuesWithLabel without the comments, for
	// a reader of the bodies alone (the release leases).
	IssueBodiesWithLabel(ctx context.Context, repo model.Repo, label string, first int) ([]*model.Issue, error)

	// Approve posts an APPROVE review pinned to headSHA, the commit the
	// reviewer saw: GitHub attaches the review to that commit, so a push
	// that lands while the confirm is up is not approved unseen ("" =
	// GitHub's current head, for callers that hold no head).
	Approve(ctx context.Context, repo model.Repo, number int, body, headSHA string) error
	Comment(ctx context.Context, repo model.Repo, number int, body string) error
	// PostComment is Comment that also returns the new comment's id, for
	// a follow-up that must name it (the release-now dispatch).
	PostComment(ctx context.Context, repo model.Repo, number int, body string) (int64, error)
	// Dispatch fires a repository_dispatch event on repo with the payload
	// (POST /repos/{repo}/dispatches; contents write).
	Dispatch(ctx context.Context, repo model.Repo, eventType string, payload map[string]any) error
	// MergePR merges only if the head is still sha (GitHub refuses
	// otherwise). method is merge, squash or rebase ("" = merge).
	MergePR(ctx context.Context, repo model.Repo, number int, sha, title, method string) (MergeResult, error)
	// RequestChanges posts a REQUEST_CHANGES review; GitHub requires a
	// body (pull requests write).
	RequestChanges(ctx context.Context, repo model.Repo, number int, body string) error
	// DismissReview dismisses one review (its database id) with a
	// message (pull requests write; your own review, or as an admin).
	DismissReview(ctx context.Context, repo model.Repo, number int, reviewID int64, message string) error
	// DispatchWorkflow fires workflow_dispatch on a workflow file at ref
	// with the inputs (actions write). GitHub answers 204 and no run id.
	DispatchWorkflow(ctx context.Context, repo model.Repo, file, ref string, inputs map[string]any) error

	// Triage writes on an issue or a PR (issues write; a PR's labels and
	// assignees are its issue's). RepoLabels is every label defined in
	// the repo (up to ten pages of 100). AddLabels and AddAssignees add
	// to what is there; RemoveLabel and RemoveAssignees take away.
	// SetIssueState closes ("closed" with reason "completed" or
	// "not_planned") or reopens ("open") an issue.
	RepoLabels(ctx context.Context, repo model.Repo) ([]model.Label, error)
	AddLabels(ctx context.Context, repo model.Repo, number int, labels []string) error
	RemoveLabel(ctx context.Context, repo model.Repo, number int, label string) error
	AddAssignees(ctx context.Context, repo model.Repo, number int, logins []string) error
	RemoveAssignees(ctx context.Context, repo model.Repo, number int, logins []string) error
	SetIssueState(ctx context.Context, repo model.Repo, number int, state, reason string) error

	// WaitingRuns is the workflow runs on headSHA waiting on an environment.
	WaitingRuns(ctx context.Context, repo model.Repo, headSHA string) ([]model.WorkflowRun, error)
	// RepoWaitingRuns is every run in repo waiting on an environment, on
	// any commit (newest first, one page of 50): how a hand-dispatched
	// run that hangs off no PR is found.
	RepoWaitingRuns(ctx context.Context, repo model.Repo) ([]model.WorkflowRun, error)
	PendingDeployments(ctx context.Context, repo model.Repo, runID int64) ([]model.PendingDeployment, error)
	// Deployments is the newest deployment to env (at most one: GitHub
	// lists the newest first); none is an empty slice.
	Deployments(ctx context.Context, repo model.Repo, env string) ([]model.Deployment, error)
	// DeploymentStatuses is a deployment's newest status (at most one).
	DeploymentStatuses(ctx context.Context, repo model.Repo, id int64) ([]model.DeploymentStatus, error)
	ApproveDeployments(ctx context.Context, repo model.Repo, runID int64, envIDs []int64, comment string) error
	// RejectDeployments rejects the run's pending deployments to envIDs:
	// the run fails at that environment.
	RejectDeployments(ctx context.Context, repo model.Repo, runID int64, envIDs []int64, comment string) error
	// RerunRun re-runs every job of a finished run; RerunFailedJobs only
	// its failed and canceled jobs (and what depends on them). CancelRun
	// cancels a queued, waiting or running run (actions write).
	RerunRun(ctx context.Context, repo model.Repo, runID int64) error
	RerunFailedJobs(ctx context.Context, repo model.Repo, runID int64) error
	CancelRun(ctx context.Context, repo model.Repo, runID int64) error
	// JobLogs is one job's log as plain text (actions read).
	JobLogs(ctx context.Context, repo model.Repo, jobID int64) (string, error)
	// WorkflowRuns is every run on headSHA, newest first.
	WorkflowRuns(ctx context.Context, repo model.Repo, headSHA string) ([]model.WorkflowRun, error)
	// WorkflowFileRuns is the runs of one workflow file (apply.yml) with
	// the event, created at or after since (zero: no bound), newest
	// first, one page of 50: how a release finds the run that carries it
	// in another repo.
	WorkflowFileRuns(ctx context.Context, repo model.Repo, file, event string, since time.Time) ([]model.WorkflowRun, error)
	// WorkflowHeadRuns is one page (1-based, 100 a page) of a workflow
	// file's runs, newest first: those on headSHA (the workflow's head
	// index, which can lag a run that just finished), or with headSHA ""
	// its newest runs.
	WorkflowHeadRuns(ctx context.Context, repo model.Repo, file, headSHA string, page int) ([]model.WorkflowRun, error)
	// WorkflowBranchRuns is one page (1-based, 100 a page) of a workflow
	// file's runs on one branch (GitHub's head branch), newest first.
	WorkflowBranchRuns(ctx context.Context, repo model.Repo, file, branch string, page int) ([]model.WorkflowRun, error)
	// RunJobs is a run's jobs with their steps (the latest attempt).
	RunJobs(ctx context.Context, repo model.Repo, runID int64) ([]model.WorkflowJob, error)

	// PRFiles is the PR's changed files (up to ten pages of 100).
	PRFiles(ctx context.Context, repo model.Repo, number int) ([]model.PRFile, error)
	PRDiff(ctx context.Context, repo model.Repo, number int) (string, error)
	Compare(ctx context.Context, repo model.Repo, base, head string) (CompareResult, error)
	// CompareCounts is Compare's counts alone (AheadBy, BehindBy,
	// TotalCommits; Commits at most one): for a reader of the counts.
	CompareCounts(ctx context.Context, repo model.Repo, base, head string) (CompareResult, error)
	// MergedSince is what merged into the first tier and into staging
	// after a moment, and the two branches' root trees.
	MergedSince(ctx context.Context, repo model.Repo, first, stage string, since time.Time) (Since, error)
	// TagRefs is the tag names under prefix ("go/" -> ["go/612", ...]).
	TagRefs(ctx context.Context, repo model.Repo, prefix string) ([]string, error)
	// BranchRefs is the branch names under prefix ("fix/" -> ["fix/a",
	// ...]): one read, however many branches match.
	BranchRefs(ctx context.Context, repo model.Repo, prefix string) ([]string, error)
	OrgRepos(ctx context.Context, org string) ([]model.RepoListing, error)
	Rulesets(ctx context.Context, repo model.Repo) ([]model.Ruleset, error)
	// Environments is a repo's deployment environments (one page of 100).
	Environments(ctx context.Context, repo model.Repo) ([]model.Environment, error)
	// BranchRules is what the active rules ask of a PR into branch.
	BranchRules(ctx context.Context, repo model.Repo, branch string) (model.BranchRules, error)
	// ChangedPaths is the changed paths of PRs nums (PathsMax at most
	// each), in batches: a PR not answered for is absent.
	ChangedPaths(ctx context.Context, repo model.Repo, nums []int) (map[int]ChangedPaths, error)
	// FileContents reads one file from a repo (its default branch, or ref):
	// the bytes and the blob sha.
	FileContents(ctx context.Context, repo model.Repo, path, ref string) ([]byte, string, error)
	// DirFiles is the names of the files (not subdirectories) in one
	// directory of a repo's default branch; a missing directory is a 404.
	DirFiles(ctx context.Context, repo model.Repo, path string) ([]string, error)

	Fortress(ctx context.Context, repos []model.Repo) (map[model.Repo]FortressData, error)
	// ReleasePRs reads every repo's release PRs into prodBranch and the
	// tips of prodBranch and stageBranch, one query per repo with at
	// most six in flight. A rate limit fails the whole call.
	ReleasePRs(ctx context.Context, repos []model.Repo, prodBranch, stageBranch string) (map[model.Repo]ReleaseRepo, error)

	// Promotion (the promote workflow). PromoteSearch reads the PRs into
	// one branch of several repos, merged since a moment or open, in one
	// search where it can (PromoteQuery). IsAncestor reports a on b's history. PRCommits is a PR's own
	// commits with their parents (up to 250, as GitHub lists them). CommitChange is a commit's
	// parents and files; BlobAt a path's blob sha at a ref (exists false
	// on a 404); BlobBase64 a blob's content; BranchHead a branch's tip.
	PromoteSearch(ctx context.Context, q PromoteQuery) (PromoteFound, error)
	IsAncestor(ctx context.Context, repo model.Repo, a, b string) (bool, error)
	PRCommits(ctx context.Context, repo model.Repo, number int) ([]CompareCommit, error)
	CommitChange(ctx context.Context, repo model.Repo, sha string) (model.CommitChange, error)
	BlobAt(ctx context.Context, repo model.Repo, path, ref string) (sha string, exists bool, err error)
	// BlobOids is the object id each "<commit>:<path>" expression names
	// ("" when it names nothing), many to a request; an expression not
	// answered is absent.
	BlobOids(ctx context.Context, repo model.Repo, exprs []string) (map[string]string, error)
	BlobBase64(ctx context.Context, repo model.Repo, sha string) (string, error)
	BranchHead(ctx context.Context, repo model.Repo, branch string) (string, error)
	// CreateBranch, DeleteRef (without "refs/"), CommitOnBranch (GitHub-
	// signed, only on expectedHead), CreatePR and CreateTag (annotated)
	// are the promotion's writes (contents and pull requests write).
	CreateBranch(ctx context.Context, repo model.Repo, branch, sha string) error
	DeleteRef(ctx context.Context, repo model.Repo, ref string) error
	CommitOnBranch(ctx context.Context, repo model.Repo, branch, expectedHead, headline, body string, adds []model.FileAdd, dels []string) (string, error)
	CreatePR(ctx context.Context, repo model.Repo, base, head, title, body string) (int, error)
	CreateTag(ctx context.Context, repo model.Repo, name, message, sha string) error
}

// Options configure New.
type Options struct {
	// Host is github.com or a GHES host; "" means go-gh's default host.
	Host string
	// Token overrides the token go-gh would find for Host.
	Token string
	// Version goes into the User-Agent ("dillodash/<version>").
	Version string
	// Timeout bounds each request (defaultTimeout when zero).
	Timeout time.Duration
	// BaseURL is an escape hatch for tests: when set, every REST path is
	// resolved against it and GraphQL posts to BaseURL + "/graphql",
	// instead of the URLs derived from Host. The go-gh HTTP client (and
	// so its headers and token) is still used, except that go-gh only
	// attaches Authorization when the request host matches Host — set
	// Host to the test server's hostname to see the token.
	BaseURL string
	// Transport replaces the default round tripper (tests).
	Transport http.RoundTripper
	// Usage counts the requests and reads GitHub's budget headers; nil
	// counts nothing. One Usage may serve several clients.
	Usage *Usage
}

// GitHub is the real Client.
type GitHub struct {
	host        string
	tokenSource string
	http        *http.Client
	restBase    string // with trailing slash
	graphqlURL  string
	lastRate    atomic.Pointer[model.RateLimit]
	// slots caps the requests in flight (maxInFlight); nil: no cap
	slots chan struct{}
	// etags remembers REST GETs for conditional requests; discovery
	// keeps its own (a discovery's reads of every repo in an
	// organization must not push the refresh's out)
	etags     etagCache
	discEtags etagCache
	// usage counts requests by source (nil: not counted)
	usage *Usage
	// heavy holds the repos the list reads in parts (listSplit) and
	// heavySearch the searches read that way (searchSplit); slowAfter
	// is how long a request may take before what it read joins them
	// (half the timeout: the next one may not make it)
	heavyMu     sync.Mutex
	heavy       map[model.Repo]time.Time // when it was found heavy (heavyFor)
	heavySearch map[string]time.Time
	// dropSearch are the searches whose last read found PRs keep drops
	// (a repo the list reads in full): they are read split, numbers
	// first, so only the PRs kept cost a row
	dropSearch map[string]bool
	slowAfter  time.Duration
	// serviceNow is the clock timeServed measures with (nil: time.Now);
	// a test moves it to make an answer slow without waiting for one
	serviceNow func() time.Time
}

// heavyFor is how long a repo or search found heavy is read in parts
// before one whole read tries again: a busy hour on GitHub's side, or a
// burst of open PRs, should not split its reads for the rest of the day.
const heavyFor = 30 * time.Minute

var _ Client = (*GitHub)(nil)

// NoTokenError is New's error when nothing holds a token for the host:
// the one place the "sign in" advice lives.
type NoTokenError struct{ Host string }

func (e *NoTokenError) Error() string {
	return fmt.Sprintf("not signed in to %s: run gh auth login (or set GH_TOKEN)", e.Host)
}

// New builds a client. The host is Options.Host, else $GH_HOST or gh's
// default host, else github.com. The token comes from Options.Token or
// auth.TokenForHost (env, gh config, or the keyring via gh); TokenSource
// says which.
func New(opts Options) (*GitHub, error) {
	host := normalizeHost(opts.Host)
	if strings.TrimSpace(opts.Host) == "" {
		if h, _ := auth.DefaultHost(); h != "" {
			host = normalizeHost(h)
		}
	}
	token, source := opts.Token, "option"
	if token == "" {
		token, source = auth.TokenForHost(host)
		if token == "" {
			return nil, &NoTokenError{Host: host}
		}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	version := opts.Version
	if version == "" {
		version = "dev"
	}
	hc, err := api.NewHTTPClient(api.ClientOptions{
		Host:         host,
		AuthToken:    token,
		Headers:      map[string]string{"User-Agent": "dillodash/" + version},
		Timeout:      timeout,
		Transport:    opts.Transport,
		LogIgnoreEnv: true, // GH_DEBUG would write to the terminal under the TUI
	})
	if err != nil {
		return nil, err
	}
	c := &GitHub{
		host:        host,
		tokenSource: source,
		http:        hc,
		restBase:    restBase(host),
		graphqlURL:  graphQLURL(host),
		slots:       make(chan struct{}, maxInFlight),
		usage:       opts.Usage,
		slowAfter:   timeout / 2,
	}
	if opts.BaseURL != "" {
		base := strings.TrimRight(opts.BaseURL, "/")
		c.restBase = base + "/"
		c.graphqlURL = base + "/graphql"
	}
	return c, nil
}

// Host is the GitHub host the client talks to.
func (c *GitHub) Host() string { return c.host }

// TokenFromEnv reports whether a TokenSource names an environment
// variable: go-gh reads GH_TOKEN, GITHUB_TOKEN, GH_ENTERPRISE_TOKEN and
// GITHUB_ENTERPRISE_TOKEN ahead of the account gh auth login stored, so
// one of those exported in a shell silently overrides the human's login.
func TokenFromEnv(source string) bool {
	switch source {
	case "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN":
		return true
	}
	return false
}

// TokenSource is where the token came from ("option", or go-gh's
// GH_TOKEN / GITHUB_TOKEN / oauth_token / keyring / ...), for
// `config check`.
func (c *GitHub) TokenSource() string { return c.tokenSource }

// LastRate is the GraphQL budget from the latest list-shaped query.
func (c *GitHub) LastRate() *model.RateLimit { return c.lastRate.Load() }

// withCost asks a query that does not read its rate limit for its cost:
// `rateLimit { cost }` costs nothing and says what the query was
// charged, for the usage counts. Mutations are left as they are.
func withCost(query string) string {
	t := strings.TrimSpace(query)
	if strings.Contains(t, "rateLimit") || !(strings.HasPrefix(t, "query") || strings.HasPrefix(t, "{")) {
		return query
	}
	i := strings.IndexByte(query, '{')
	if i < 0 {
		return query
	}
	return query[:i+1] + "\n  rateLimit { cost }" + query[i+1:]
}

func (c *GitHub) setRate(r *model.RateLimit) {
	if r != nil && r.Limit > 0 {
		c.lastRate.Store(r)
	}
}

// ---- transport ---------------------------------------------------------

const (
	acceptJSON = "application/vnd.github+json"
	acceptDiff = "application/vnd.github.v3.diff"
)

// restURL resolves a path (or an absolute URL) against the REST base.
func (c *GitHub) restURL(path string) string {
	if strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://") {
		return path
	}
	return c.restBase + strings.TrimLeft(path, "/")
}

// do performs one request and returns the body, the response headers
// and status. Every failure is an *Error: HTTP errors carry the status
// and GitHub's message (plus RetryAt on a rate-limited 403/429), a
// transport failure is "network error: ...".
func (c *GitHub) do(ctx context.Context, method, rawURL string, payload any, accept string) ([]byte, http.Header, error) {
	return c.doH(ctx, method, rawURL, payload, accept, nil)
}

// doH is do with extra request headers (If-None-Match). A 304 answers
// an *Error with Status 304 and the response headers.
func (c *GitHub) doH(ctx context.Context, method, rawURL string, payload any, accept string, hdr map[string]string) ([]byte, http.Header, error) {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, nil, &Error{Method: method, URL: rawURL, Message: "bad request body: " + err.Error(), NotSent: true}
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, nil, &Error{Method: method, URL: rawURL, Message: "bad request: " + err.Error(), NotSent: true}
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	// a context already ended goes no further: acquire picks a free slot
	// or the ended context at random, and Do would then fail unsent
	if err := ctx.Err(); err != nil {
		return nil, nil, &Error{Method: method, URL: rawURL, Message: "network error: " + netErrorText(err), NotSent: true}
	}
	if err := c.acquire(ctx); err != nil {
		// still waiting for a slot: nothing went out
		return nil, nil, &Error{Method: method, URL: rawURL, Message: "network error: " + netErrorText(err), NotSent: true}
	}
	defer c.release()
	if t := served(ctx); t != nil {
		now := c.serviceNow
		if now == nil {
			now = time.Now
		}
		began := now()
		defer func() { t.Add(int64(now().Sub(began))) }()
	}
	resp, err := c.http.Do(req)
	gql := rawURL == c.graphqlURL
	if err != nil {
		c.usage.record(ctx, method, rawURL, 0, nil, gql)
		return nil, nil, &Error{Method: method, URL: rawURL, Message: "network error: " + netErrorText(err)}
	}
	defer resp.Body.Close()
	c.usage.record(ctx, method, rawURL, resp.StatusCode, resp.Header, gql)
	if resp.StatusCode == http.StatusNotModified {
		return nil, resp.Header, &Error{Method: method, URL: rawURL, Status: http.StatusNotModified, Message: "not modified"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.Header, httpError(method, rawURL, resp)
	}
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		// a timeout or a dropped connection while reading the response
		return nil, resp.Header, &Error{Method: method, URL: rawURL, Message: "network error: " + netErrorText(err)}
	}
	return out, resp.Header, nil
}

// servedKey keys a request's service clock in its context (timeServed).
type servedKey struct{}

// timeServed is ctx with a clock that adds up how long GitHub took to
// answer the requests made with it: from a request slot to the last
// byte, never the wait for the slot (eight requests at a time). A read
// that queued behind the others was not slow; GitHub was not.
func timeServed(ctx context.Context) (context.Context, *atomic.Int64) {
	t := new(atomic.Int64)
	return context.WithValue(ctx, servedKey{}, t), t
}

func served(ctx context.Context) *atomic.Int64 {
	t, _ := ctx.Value(servedKey{}).(*atomic.Int64)
	return t
}

// httpError turns a non-2xx response into an *Error, reading GitHub's
// message from the JSON body when there is one. go-gh's HandleHTTPError
// does the parsing.
func httpError(method, rawURL string, resp *http.Response) *Error {
	e := &Error{Method: method, URL: rawURL, Status: resp.StatusCode, Message: resp.Status}
	if herr, ok := api.HandleHTTPError(resp).(*api.HTTPError); ok && herr.Message != "" {
		e.Message = herr.Message
	}
	// a rate limit (headers, or a 429 / secondary-limit 403 without
	// them): record when to retry so the caller backs off instead of
	// hammering the wall every tick
	if at, ok := retryAt(resp.StatusCode, e.Message, resp.Header, clock.Now()); ok {
		e.RetryAt = at
	}
	return e
}

func netErrorText(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return "timed out"
		}
		return ue.Err.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	s := err.Error()
	if s == "" {
		return fmt.Sprintf("%T", err)
	}
	return s
}

// restJSON performs a REST call and decodes the JSON body into out
// (nil to discard). An empty body is fine when out is nil.
func (c *GitHub) restJSON(ctx context.Context, method, path string, payload, out any) error {
	rawURL := c.restURL(path)
	var body []byte
	var err error
	if method == http.MethodGet && payload == nil {
		// a read: shared within a refresh, conditional across them
		body, err = c.getShared(ctx, rawURL, acceptJSON)
	} else {
		body, _, err = c.do(ctx, method, rawURL, payload, acceptJSON)
	}
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &Error{Method: method, URL: rawURL,
			Message: fmt.Sprintf("bad response from %s %s: %v", method, rawURL, err)}
	}
	return nil
}

// restRaw performs a GET with a custom Accept and returns the body as
// text.
func (c *GitHub) restRaw(ctx context.Context, path, accept string) (string, error) {
	body, _, err := c.do(ctx, http.MethodGet, c.restURL(path), nil, accept)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// gqlError is one entry of a GraphQL response's errors[].
type gqlError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Path    []any  `json:"path"`
}

// pathIs reports whether the error's path starts with the given keys.
func (e gqlError) pathIs(keys ...string) bool {
	if len(e.Path) < len(keys) {
		return false
	}
	for i, k := range keys {
		s, ok := e.Path[i].(string)
		if !ok || s != k {
			return false
		}
	}
	return true
}

// gqlData is a GraphQL response's data as one raw message per top-level
// field (an alias, "repository", "rateLimit"...).
type gqlData map[string]json.RawMessage

// get decodes one top-level field into out; ok is false when the field
// is absent or null.
func (d gqlData) get(key string, out any) (bool, error) {
	raw, ok := d[key]
	if !ok || isNull(raw) {
		return false, nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return false, err
	}
	return true, nil
}

func isNull(raw json.RawMessage) bool {
	return len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// graphql posts a query and returns (data, errors). GraphQL can return
// partial data alongside errors (e.g. the token can't see commits/checks
// but can see the PRs): use what we got; only a fully failed query is
// an error. GraphQL rate limiting arrives as HTTP 200 + a RATE_LIMITED
// error: its RetryAt comes from the response headers, or now+60s when
// they are absent, so we still stop hammering.
func (c *GitHub) graphql(ctx context.Context, query string, variables map[string]any) (gqlData, []gqlError, error) {
	rawURL := c.graphqlURL
	query = withCost(query)
	payload := map[string]any{"query": query, "variables": variables}
	body, hdrs, err := c.do(ctx, http.MethodPost, rawURL, payload, acceptJSON)
	if err != nil {
		status := 0
		if e, ok := AsError(err); ok {
			status = e.Status
		}
		// a canceled context never sent it (or no longer waits for it):
		// no line, or the trace counts a request that never went out
		if !errors.Is(err, context.Canceled) {
			c.usage.recordGQLFail(ctx, query, status, IsRateLimit(err))
		}
		return nil, nil, err
	}
	var out struct {
		Data   gqlData    `json:"data"`
		Errors []gqlError `json:"errors"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, nil, &Error{Method: http.MethodPost, URL: rawURL,
			Message: fmt.Sprintf("bad response from POST %s: %v", rawURL, err)}
	}
	if len(out.Data) == 0 {
		e := &Error{Method: http.MethodPost, URL: rawURL, Message: "GraphQL error"}
		if len(out.Errors) > 0 {
			e0 := out.Errors[0]
			if e0.Message != "" {
				e.Message = e0.Message
			}
			if e0.Type == "RATE_LIMITED" || strings.Contains(strings.ToLower(e0.Message), "rate limit") {
				// a 200 with RATE_LIMITED is a secondary limit in all but
				// status: the headers when they say, else the floor
				e.RetryAt, _ = retryAt(http.StatusTooManyRequests, e0.Message, hdrs, clock.Now())
			}
		}
		c.usage.recordGQLFail(ctx, query, http.StatusOK, !e.RetryAt.IsZero())
		return nil, out.Errors, e
	}
	cost := 1 // a mutation, or a query GitHub did not price
	if raw, ok := out.Data["rateLimit"]; ok && !isNull(raw) {
		var rl model.RateLimit
		if json.Unmarshal(raw, &rl) == nil {
			c.setRate(&rl)
			if rl.Cost > 0 {
				cost = rl.Cost
			}
		}
	}
	c.usage.recordCost(ctx, query, cost)
	return out.Data, out.Errors, nil
}

// repoNode decodes data[key] (a repository(...) field) into out. A null
// repository means a repo typo or a token that can't see it — not
// "nothing open".
func repoNode(data gqlData, errs []gqlError, key string, out any) error {
	ok, err := data.get(key, out)
	if err != nil {
		return &Error{Message: "bad response: " + err.Error()}
	}
	if !ok {
		msg := "not found"
		for _, e := range errs {
			if (len(e.Path) == 0 || e.pathIs(key)) && e.Message != "" {
				msg = e.Message
				break
			}
		}
		return &Error{Message: "repository not visible to this token: " + msg}
	}
	return nil
}

func repoVars(repo model.Repo) map[string]any {
	return map[string]any{"owner": repo.Owner, "name": repo.Name}
}

func repoPath(repo model.Repo, rest string) string {
	return "repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name) + "/" + rest
}
