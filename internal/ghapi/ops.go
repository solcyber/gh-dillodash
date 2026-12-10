package ghapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// ---- GraphQL reads -----------------------------------------------------

// Whoami is the token's login.
func (c *GitHub) Whoami(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := c.restJSON(ctx, http.MethodGet, "user", nil, &u); err != nil {
		return "", err
	}
	return u.Login, nil
}

// TeamMembership is TeamMember's answer.
type TeamMembership struct {
	Member   bool // an active member (a pending invitation is not)
	Readable bool // the token can read the team; false: Member says nothing
}

// TeamMember reads org/team, then login's membership in it. A 403 or 404
// on the team itself means the token cannot see it (unreadable, no
// error); a 404 on the membership, with the team readable, means login
// is not a member. A rate-limited 403 is an error, not "unreadable": the
// caller would otherwise remember a passing limit as the token's reach.
func (c *GitHub) TeamMember(ctx context.Context, org, team, login string) (TeamMembership, error) {
	base := "orgs/" + url.PathEscape(org) + "/teams/" + url.PathEscape(team)
	if err := c.restJSON(ctx, http.MethodGet, base, nil, nil); err != nil {
		if e, ok := AsError(err); ok && !e.IsRateLimit() && (e.Status == http.StatusForbidden || e.Status == http.StatusNotFound) {
			return TeamMembership{}, nil
		}
		return TeamMembership{}, err
	}
	var m struct {
		State string `json:"state"`
	}
	if err := c.restJSON(ctx, http.MethodGet, base+"/memberships/"+url.PathEscape(login), nil, &m); err != nil {
		if e, ok := AsError(err); ok && !e.IsRateLimit() {
			switch e.Status {
			case http.StatusNotFound:
				return TeamMembership{Readable: true}, nil
			case http.StatusForbidden:
				return TeamMembership{}, nil
			}
		}
		return TeamMembership{}, err
	}
	return TeamMembership{Member: m.State == "active", Readable: true}, nil
}

// PRDetail is the detail query's view of a PR.
func (c *GitHub) PRDetail(ctx context.Context, repo model.Repo, number int) (*model.PR, error) {
	vars := repoVars(repo)
	vars["number"] = number
	data, errs, err := c.graphql(ctx, prDetailQuery, vars)
	if err != nil {
		return nil, err
	}
	var node struct {
		PullRequest *model.PR `json:"pullRequest"`
	}
	if err := repoNode(data, errs, "repository", &node); err != nil {
		return nil, err
	}
	if node.PullRequest == nil {
		// a field GitHub could not answer for nulls the whole PR: say
		// that, not "not a pull request"
		for _, e := range errs {
			if e.Message != "" && len(e.Path) > 2 && e.pathIs("repository", "pullRequest") {
				return nil, &Error{Message: fmt.Sprintf("GitHub would not read #%d in %s: %s", number, repo, e.Message)}
			}
		}
		return nil, &Error{Message: fmt.Sprintf("#%d is not a pull request in %s", number, repo), NotFound: true}
	}
	node.PullRequest.Repo = repo
	return node.PullRequest, nil
}

// PRHead is a PR's head commit, state and base branch, and nothing else.
func (c *GitHub) PRHead(ctx context.Context, repo model.Repo, number int) (oid, state, base string, err error) {
	vars := repoVars(repo)
	vars["number"] = number
	data, errs, err := c.graphql(ctx, prHeadQuery, vars)
	if err != nil {
		return "", "", "", err
	}
	var node struct {
		PullRequest *struct {
			HeadRefOid  string `json:"headRefOid"`
			State       string `json:"state"`
			BaseRefName string `json:"baseRefName"`
		} `json:"pullRequest"`
	}
	if err := repoNode(data, errs, "repository", &node); err != nil {
		return "", "", "", err
	}
	if node.PullRequest == nil {
		return "", "", "", &Error{Message: fmt.Sprintf("#%d is not a pull request in %s", number, repo), NotFound: true}
	}
	p := node.PullRequest
	return p.HeadRefOid, p.State, p.BaseRefName, nil
}

// IssueDetail is the detail query's view of an issue.
func (c *GitHub) IssueDetail(ctx context.Context, repo model.Repo, number int) (*model.Issue, error) {
	vars := repoVars(repo)
	vars["number"] = number
	data, errs, err := c.graphql(ctx, issueDetailQuery, vars)
	if err != nil {
		return nil, err
	}
	var node struct {
		Issue *model.Issue `json:"issue"`
	}
	if err := repoNode(data, errs, "repository", &node); err != nil {
		return nil, err
	}
	if node.Issue == nil {
		return nil, &Error{Message: fmt.Sprintf("#%d is not an issue in %s", number, repo), NotFound: true}
	}
	node.Issue.Repo = repo
	return node.Issue, nil
}

// AssignableUsers is who can be assigned in the repo (first 50).
func (c *GitHub) AssignableUsers(ctx context.Context, repo model.Repo) ([]model.Actor, error) {
	data, errs, err := c.graphql(ctx, usersQuery, repoVars(repo))
	if err != nil {
		return nil, err
	}
	var node struct {
		AssignableUsers struct {
			Nodes []model.Actor `json:"nodes"`
		} `json:"assignableUsers"`
	}
	if err := repoNode(data, errs, "repository", &node); err != nil {
		return nil, err
	}
	return node.AssignableUsers.Nodes, nil
}

// PRComments is the PR's last 100 comments.
func (c *GitHub) PRComments(ctx context.Context, repo model.Repo, number int) ([]model.Comment, error) {
	vars := repoVars(repo)
	vars["number"] = number
	data, errs, err := c.graphql(ctx, prCommentsQuery, vars)
	if err != nil {
		return nil, err
	}
	var node struct {
		PullRequest *struct {
			Comments model.Comments `json:"comments"`
		} `json:"pullRequest"`
	}
	if err := repoNode(data, errs, "repository", &node); err != nil {
		return nil, err
	}
	if node.PullRequest == nil {
		return nil, &Error{Message: fmt.Sprintf("#%d is not a pull request in %s", number, repo), NotFound: true}
	}
	return node.PullRequest.Comments.Nodes, nil
}

// IssuesWithLabel is the open issues carrying label, newest first, with
// their last 100 comments. first <= 0 means 10.
func (c *GitHub) IssuesWithLabel(ctx context.Context, repo model.Repo, label string, first int) ([]*model.Issue, error) {
	return c.issuesWithLabel(ctx, issuesWithLabelQuery, repo, label, first)
}

// IssueBodiesWithLabel is IssuesWithLabel without the comments.
func (c *GitHub) IssueBodiesWithLabel(ctx context.Context, repo model.Repo, label string, first int) ([]*model.Issue, error) {
	return c.issuesWithLabel(ctx, issueBodiesWithLabelQuery, repo, label, first)
}

func (c *GitHub) issuesWithLabel(ctx context.Context, query string, repo model.Repo, label string, first int) ([]*model.Issue, error) {
	if first <= 0 {
		first = 10
	}
	vars := repoVars(repo)
	vars["label"] = label
	vars["first"] = first
	data, errs, err := c.graphql(ctx, query, vars)
	if err != nil {
		return nil, err
	}
	var node struct {
		Issues struct {
			Nodes []*model.Issue `json:"nodes"`
		} `json:"issues"`
	}
	if err := repoNode(data, errs, "repository", &node); err != nil {
		return nil, err
	}
	out := make([]*model.Issue, 0, len(node.Issues.Nodes))
	for _, is := range node.Issues.Nodes {
		if is != nil {
			is.Repo = repo
			out = append(out, is)
		}
	}
	return out, nil
}

// ---- REST writes -------------------------------------------------------

// Approve posts an APPROVE review on headSHA (commit_id), the commit
// the reviewer read; "" leaves it to GitHub's current head.
func (c *GitHub) Approve(ctx context.Context, repo model.Repo, number int, body, headSHA string) error {
	req := map[string]any{"event": "APPROVE", "body": body}
	if headSHA != "" {
		req["commit_id"] = headSHA
	}
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("pulls/%d/reviews", number)), req, nil)
}

// Comment posts an issue/PR comment.
func (c *GitHub) Comment(ctx context.Context, repo model.Repo, number int, body string) error {
	_, err := c.PostComment(ctx, repo, number, body)
	return err
}

// PostComment posts an issue/PR comment and returns its id.
func (c *GitHub) PostComment(ctx context.Context, repo model.Repo, number int, body string) (int64, error) {
	var res struct {
		ID int64 `json:"id"`
	}
	err := c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("issues/%d/comments", number)),
		map[string]any{"body": body}, &res)
	return res.ID, err
}

// RepoLabels is every label defined in the repo, in GitHub's order (up
// to ten pages of 100).
func (c *GitHub) RepoLabels(ctx context.Context, repo model.Repo) ([]model.Label, error) {
	var out []model.Label
	for page := 1; page <= 10; page++ {
		var batch []model.Label
		if err := c.restJSON(ctx, http.MethodGet, repoPath(repo, fmt.Sprintf("labels?per_page=100&page=%d", page)), nil, &batch); err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return out, nil
}

// AddLabels adds labels to an issue or a PR.
func (c *GitHub) AddLabels(ctx context.Context, repo model.Repo, number int, labels []string) error {
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("issues/%d/labels", number)),
		map[string]any{"labels": labels}, nil)
}

// RemoveLabel removes one label from an issue or a PR.
func (c *GitHub) RemoveLabel(ctx context.Context, repo model.Repo, number int, label string) error {
	return c.restJSON(ctx, http.MethodDelete, repoPath(repo, fmt.Sprintf("issues/%d/labels/%s", number, url.PathEscape(label))), nil, nil)
}

// AddAssignees assigns logins to an issue or a PR.
func (c *GitHub) AddAssignees(ctx context.Context, repo model.Repo, number int, logins []string) error {
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("issues/%d/assignees", number)),
		map[string]any{"assignees": logins}, nil)
}

// RemoveAssignees unassigns logins from an issue or a PR.
func (c *GitHub) RemoveAssignees(ctx context.Context, repo model.Repo, number int, logins []string) error {
	return c.restJSON(ctx, http.MethodDelete, repoPath(repo, fmt.Sprintf("issues/%d/assignees", number)),
		map[string]any{"assignees": logins}, nil)
}

// SetIssueState closes or reopens an issue: state "closed" with reason
// "completed" or "not_planned", or "open" (reason "reopened").
func (c *GitHub) SetIssueState(ctx context.Context, repo model.Repo, number int, state, reason string) error {
	body := map[string]any{"state": state}
	if reason != "" {
		body["state_reason"] = reason
	}
	return c.restJSON(ctx, http.MethodPatch, repoPath(repo, fmt.Sprintf("issues/%d", number)), body, nil)
}

// Dispatch fires a repository_dispatch event (the receiving repo's
// workflows subscribe to eventType). GitHub answers 204.
func (c *GitHub) Dispatch(ctx context.Context, repo model.Repo, eventType string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, "dispatches"),
		map[string]any{"event_type": eventType, "client_payload": payload}, nil)
}

// MergePR merges the PR, only if its head is still sha (GitHub refuses
// otherwise). method is merge, squash or rebase; "" means merge.
func (c *GitHub) MergePR(ctx context.Context, repo model.Repo, number int, sha, title, method string) (MergeResult, error) {
	if method == "" {
		method = "merge"
	}
	payload := map[string]any{"merge_method": method}
	if sha != "" {
		payload["sha"] = sha
	}
	if title != "" {
		payload["commit_title"] = title
	}
	var res MergeResult
	err := c.restJSON(ctx, http.MethodPut, repoPath(repo, fmt.Sprintf("pulls/%d/merge", number)), payload, &res)
	return res, err
}

// RequestChanges posts a REQUEST_CHANGES review; GitHub refuses one
// with an empty body.
func (c *GitHub) RequestChanges(ctx context.Context, repo model.Repo, number int, body string) error {
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("pulls/%d/reviews", number)),
		map[string]any{"event": "REQUEST_CHANGES", "body": body}, nil)
}

// DismissReview dismisses a review with a message.
func (c *GitHub) DismissReview(ctx context.Context, repo model.Repo, number int, reviewID int64, message string) error {
	return c.restJSON(ctx, http.MethodPut, repoPath(repo, fmt.Sprintf("pulls/%d/reviews/%d/dismissals", number, reviewID)),
		map[string]any{"message": message, "event": "DISMISS"}, nil)
}

// DispatchWorkflow fires workflow_dispatch on a workflow file (its file
// name or id) at ref. GitHub answers 204.
func (c *GitHub) DispatchWorkflow(ctx context.Context, repo model.Repo, file, ref string, inputs map[string]any) error {
	if inputs == nil {
		inputs = map[string]any{}
	}
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, "actions/workflows/"+url.PathEscape(file)+"/dispatches"),
		map[string]any{"ref": ref, "inputs": inputs}, nil)
}

// ---- Actions -----------------------------------------------------------

type runsPage struct {
	WorkflowRuns []model.WorkflowRun `json:"workflow_runs"`
}

// WaitingRuns is the workflow runs on headSHA waiting on an environment.
func (c *GitHub) WaitingRuns(ctx context.Context, repo model.Repo, headSHA string) ([]model.WorkflowRun, error) {
	var page runsPage
	path := repoPath(repo, "actions/runs?head_sha="+url.QueryEscape(headSHA)+"&status=waiting&per_page=50")
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	return page.WorkflowRuns, nil
}

// RepoWaitingRuns is every run in repo waiting on an environment, newest
// first, one page of 50 (a repo with more waiting runs than that has a
// bigger problem than a dashboard).
func (c *GitHub) RepoWaitingRuns(ctx context.Context, repo model.Repo) ([]model.WorkflowRun, error) {
	var page runsPage
	if err := c.restJSON(ctx, http.MethodGet, repoPath(repo, "actions/runs?status=waiting&per_page=50"), nil, &page); err != nil {
		return nil, err
	}
	return page.WorkflowRuns, nil
}

// WorkflowRuns is every run on headSHA (newest first, up to 100).
func (c *GitHub) WorkflowRuns(ctx context.Context, repo model.Repo, headSHA string) ([]model.WorkflowRun, error) {
	var page runsPage
	path := repoPath(repo, "actions/runs?head_sha="+url.QueryEscape(headSHA)+"&per_page=100")
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	return page.WorkflowRuns, nil
}

// WorkflowFileRuns is one page of a workflow file's runs with the event,
// created at or after since (zero: unbounded), newest first. The
// created filter keeps a busy repo from pushing the run we want past
// the page.
func (c *GitHub) WorkflowFileRuns(ctx context.Context, repo model.Repo, file, event string, since time.Time) ([]model.WorkflowRun, error) {
	q := "per_page=50"
	if event != "" {
		q += "&event=" + url.QueryEscape(event)
	}
	if !since.IsZero() {
		q += "&created=" + url.QueryEscape(">="+since.UTC().Format(time.RFC3339))
	}
	var page runsPage
	path := repoPath(repo, "actions/workflows/"+url.PathEscape(file)+"/runs?"+q)
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	return page.WorkflowRuns, nil
}

// WorkflowHeadRuns is one page (1-based, 100 a page) of a workflow
// file's runs, newest first: those on headSHA, or with headSHA "" its
// newest runs.
func (c *GitHub) WorkflowHeadRuns(ctx context.Context, repo model.Repo, file, headSHA string, page int) ([]model.WorkflowRun, error) {
	q := fmt.Sprintf("per_page=100&page=%d", max(1, page))
	if headSHA != "" {
		q += "&head_sha=" + url.QueryEscape(headSHA)
	}
	var out runsPage
	path := repoPath(repo, "actions/workflows/"+url.PathEscape(file)+"/runs?"+q)
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.WorkflowRuns, nil
}

// WorkflowBranchRuns is one page (1-based, 100 a page) of a workflow
// file's runs whose head branch is branch, newest first: a busy
// workflow's runs on one branch without paging through every other
// branch's.
func (c *GitHub) WorkflowBranchRuns(ctx context.Context, repo model.Repo, file, branch string, page int) ([]model.WorkflowRun, error) {
	q := fmt.Sprintf("per_page=100&page=%d&branch=%s", max(1, page), url.QueryEscape(branch))
	var out runsPage
	path := repoPath(repo, "actions/workflows/"+url.PathEscape(file)+"/runs?"+q)
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.WorkflowRuns, nil
}

// RunJobs is a run's jobs with their steps; GitHub's default filter
// returns the latest attempt's jobs.
func (c *GitHub) RunJobs(ctx context.Context, repo model.Repo, runID int64) ([]model.WorkflowJob, error) {
	var page struct {
		Jobs []model.WorkflowJob `json:"jobs"`
	}
	path := repoPath(repo, fmt.Sprintf("actions/runs/%d/jobs?per_page=100", runID))
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &page); err != nil {
		return nil, err
	}
	return page.Jobs, nil
}

// PendingDeployments is the environments a run waits on.
func (c *GitHub) PendingDeployments(ctx context.Context, repo model.Repo, runID int64) ([]model.PendingDeployment, error) {
	var out []model.PendingDeployment
	path := repoPath(repo, fmt.Sprintf("actions/runs/%d/pending_deployments", runID))
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Deployments is the newest deployment to env: one page of one (GitHub
// lists deployments newest first). A conditional read, like every GET.
func (c *GitHub) Deployments(ctx context.Context, repo model.Repo, env string) ([]model.Deployment, error) {
	var out []model.Deployment
	path := repoPath(repo, "deployments?environment="+url.QueryEscape(env)+"&per_page=1")
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// DeploymentStatuses is the deployment's newest status: one page of one.
func (c *GitHub) DeploymentStatuses(ctx context.Context, repo model.Repo, id int64) ([]model.DeploymentStatus, error) {
	var out []model.DeploymentStatus
	path := repoPath(repo, fmt.Sprintf("deployments/%d/statuses?per_page=1", id))
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ApproveDeployments approves the run's pending deployments to envIDs.
func (c *GitHub) ApproveDeployments(ctx context.Context, repo model.Repo, runID int64, envIDs []int64, comment string) error {
	if envIDs == nil {
		envIDs = []int64{}
	}
	path := repoPath(repo, fmt.Sprintf("actions/runs/%d/pending_deployments", runID))
	return c.restJSON(ctx, http.MethodPost, path,
		map[string]any{"environment_ids": envIDs, "state": "approved", "comment": comment}, nil)
}

// RejectDeployments rejects the run's pending deployments to envIDs.
func (c *GitHub) RejectDeployments(ctx context.Context, repo model.Repo, runID int64, envIDs []int64, comment string) error {
	if envIDs == nil {
		envIDs = []int64{}
	}
	path := repoPath(repo, fmt.Sprintf("actions/runs/%d/pending_deployments", runID))
	return c.restJSON(ctx, http.MethodPost, path,
		map[string]any{"environment_ids": envIDs, "state": "rejected", "comment": comment}, nil)
}

// RerunRun re-runs every job of a run.
func (c *GitHub) RerunRun(ctx context.Context, repo model.Repo, runID int64) error {
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("actions/runs/%d/rerun", runID)), map[string]any{}, nil)
}

// RerunFailedJobs re-runs a run's failed jobs.
func (c *GitHub) RerunFailedJobs(ctx context.Context, repo model.Repo, runID int64) error {
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("actions/runs/%d/rerun-failed-jobs", runID)), map[string]any{}, nil)
}

// CancelRun cancels a run.
func (c *GitHub) CancelRun(ctx context.Context, repo model.Repo, runID int64) error {
	return c.restJSON(ctx, http.MethodPost, repoPath(repo, fmt.Sprintf("actions/runs/%d/cancel", runID)), nil, nil)
}

// JobLogs is a job's log: GitHub answers with a redirect to a signed
// URL, which the HTTP client follows (and drops the token for).
func (c *GitHub) JobLogs(ctx context.Context, repo model.Repo, jobID int64) (string, error) {
	return c.restRaw(ctx, repoPath(repo, fmt.Sprintf("actions/jobs/%d/logs", jobID)), acceptJSON)
}

// ---- REST reads --------------------------------------------------------

// maxPages bounds every paged listing (1000 items is plenty).
const maxPages = 10

// PRFiles is the PR's changed files, up to ten pages of 100.
func (c *GitHub) PRFiles(ctx context.Context, repo model.Repo, number int) ([]model.PRFile, error) {
	var files []model.PRFile
	for page := 1; page <= maxPages; page++ {
		var batch []model.PRFile
		path := repoPath(repo, fmt.Sprintf("pulls/%d/files?per_page=100&page=%d", number, page))
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		files = append(files, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return files, nil
}

// PRDiff is the PR's unified diff.
func (c *GitHub) PRDiff(ctx context.Context, repo model.Repo, number int) (string, error) {
	return c.restRaw(ctx, repoPath(repo, fmt.Sprintf("pulls/%d", number)), acceptDiff)
}

// Compare is REST compare base...head: how far head is ahead, and its
// commits (the first page, up to 250).
func (c *GitHub) Compare(ctx context.Context, repo model.Repo, base, head string) (CompareResult, error) {
	return c.compare(ctx, repo, base, head, 250)
}

// CompareCounts is Compare with one commit a page: the counts are on
// every page, so a reader of the counts alone (the stale-approval ahead
// count) does not download 250 commits. GitHub still lists the changed
// files on a compare's first page.
func (c *GitHub) CompareCounts(ctx context.Context, repo model.Repo, base, head string) (CompareResult, error) {
	return c.compare(ctx, repo, base, head, 1)
}

func (c *GitHub) compare(ctx context.Context, repo model.Repo, base, head string, perPage int) (CompareResult, error) {
	var raw struct {
		AheadBy      int `json:"ahead_by"`
		BehindBy     int `json:"behind_by"`
		TotalCommits int `json:"total_commits"`
		BaseCommit   struct {
			SHA string `json:"sha"`
		} `json:"base_commit"`
		MergeBaseCommit struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
		Commits []struct {
			SHA    string `json:"sha"`
			Commit struct {
				Message string `json:"message"`
			} `json:"commit"`
			Parents []struct {
				SHA string `json:"sha"`
			} `json:"parents"`
		} `json:"commits"`
	}
	path := repoPath(repo, "compare/"+url.PathEscape(base)+"..."+url.PathEscape(head)+"?per_page="+strconv.Itoa(perPage))
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return CompareResult{}, err
	}
	res := CompareResult{AheadBy: raw.AheadBy, BehindBy: raw.BehindBy, TotalCommits: raw.TotalCommits,
		BaseSHA: raw.BaseCommit.SHA, MergeBaseSHA: raw.MergeBaseCommit.SHA}
	for _, cm := range raw.Commits {
		cc := CompareCommit{SHA: cm.SHA, Message: cm.Commit.Message}
		for _, p := range cm.Parents {
			cc.Parents = append(cc.Parents, p.SHA)
		}
		res.Commits = append(res.Commits, cc)
	}
	return res, nil
}

// TagRefs is the tag names under prefix ("go/" -> ["go/612", ...]).
func (c *GitHub) TagRefs(ctx context.Context, repo model.Repo, prefix string) ([]string, error) {
	var refs []struct {
		Ref string `json:"ref"`
	}
	path := repoPath(repo, "git/matching-refs/tags/"+strings.TrimLeft(prefix, "/"))
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &refs); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if strings.HasPrefix(r.Ref, "refs/tags/") {
			out = append(out, strings.TrimPrefix(r.Ref, "refs/tags/"))
		}
	}
	return out, nil
}

// BranchRefs is the branch names under prefix: one matching-refs read.
func (c *GitHub) BranchRefs(ctx context.Context, repo model.Repo, prefix string) ([]string, error) {
	var refs []struct {
		Ref string `json:"ref"`
	}
	path := repoPath(repo, "git/matching-refs/heads/"+escapeRef(strings.TrimLeft(prefix, "/")))
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &refs); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if strings.HasPrefix(r.Ref, "refs/heads/") {
			out = append(out, strings.TrimPrefix(r.Ref, "refs/heads/"))
		}
	}
	return out, nil
}

// OrgRepos is every repo of the org (up to ten pages of 100).
func (c *GitHub) OrgRepos(ctx context.Context, org string) ([]model.RepoListing, error) {
	var repos []model.RepoListing
	for page := 1; page <= maxPages; page++ {
		var batch []model.RepoListing
		path := fmt.Sprintf("orgs/%s/repos?type=all&per_page=100&page=%d", url.PathEscape(org), page)
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		for _, r := range batch {
			if r.Name != "" {
				repos = append(repos, r)
			}
		}
		if len(batch) < 100 {
			break
		}
	}
	return repos, nil
}

// Environments is a repo's deployment environments, one page of 100 (a
// repo with more has bigger problems than a dashboard). A repeat is a
// conditional request (a 304 costs no rate limit) through discovery's
// own ETag cache: a discovery reads every repo of an organization, and
// must not push the refresh's own reads out of theirs.
func (c *GitHub) Environments(ctx context.Context, repo model.Repo) ([]model.Environment, error) {
	body, err := c.getCachedIn(ctx, &c.discEtags, c.restURL(repoPath(repo, "environments?per_page=100")), acceptJSON)
	if err != nil {
		return nil, err
	}
	var out struct {
		Environments []model.Environment `json:"environments"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, &Error{Method: http.MethodGet, URL: repoPath(repo, "environments"), Message: "bad response: " + err.Error()}
	}
	return out.Environments, nil
}

// Rulesets is the rulesets that apply to a repo (org and repo sourced).
// Discovery reads it for every repo of an organization, so, like
// Environments, a repeat is a conditional request through discovery's
// own ETag cache.
func (c *GitHub) Rulesets(ctx context.Context, repo model.Repo) ([]model.Ruleset, error) {
	body, err := c.getCachedIn(ctx, &c.discEtags, c.restURL(repoPath(repo, "rulesets")), acceptJSON)
	if err != nil {
		return nil, err
	}
	var out []model.Ruleset
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, &Error{Method: http.MethodGet, URL: repoPath(repo, "rulesets"), Message: "bad response: " + err.Error()}
	}
	return out, nil
}

// BranchRules reads what the active rules ask of a PR into branch: the
// required status checks, the approvals and a code owner's review. A
// repeat is a conditional request. Classic branch protection is not
// read (it needs an admin token), so a repo without rulesets answers
// Known with nothing asked.
func (c *GitHub) BranchRules(ctx context.Context, repo model.Repo, branch string) (model.BranchRules, error) {
	var raw []struct {
		Type       string `json:"type"`
		Parameters struct {
			RequiredStatusChecks []struct {
				Context string `json:"context"`
			} `json:"required_status_checks"`
			Approvals int  `json:"required_approving_review_count"`
			CodeOwner bool `json:"require_code_owner_review"`
			// required reviewers by file pattern: read only for whether
			// there are any
			RequiredReviewers []json.RawMessage `json:"required_reviewers"`
		} `json:"parameters"`
	}
	if err := c.restJSON(ctx, http.MethodGet, repoPath(repo, "rules/branches/"+url.PathEscape(branch)+"?per_page=100"), nil, &raw); err != nil {
		return model.BranchRules{}, err
	}
	out := model.BranchRules{Known: true}
	seen := map[string]bool{}
	for _, r := range raw {
		switch r.Type {
		case "required_status_checks":
			for _, c := range r.Parameters.RequiredStatusChecks {
				if c.Context != "" && !seen[c.Context] {
					seen[c.Context] = true
					out.RequiredChecks = append(out.RequiredChecks, c.Context)
				}
			}
		case "pull_request":
			// several rulesets on one branch: the strictest of each
			if r.Parameters.Approvals > out.Approvals {
				out.Approvals = r.Parameters.Approvals
			}
			out.CodeOwner = out.CodeOwner || r.Parameters.CodeOwner
			out.ReviewersByPath = out.ReviewersByPath || len(r.Parameters.RequiredReviewers) > 0
		}
	}
	return out, nil
}

// DirFiles lists one directory through the contents API: the names of
// its files.
func (c *GitHub) DirFiles(ctx context.Context, repo model.Repo, path string) ([]string, error) {
	var entries []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	segs := strings.Split(strings.Trim(path, "/"), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	if err := c.restJSON(ctx, http.MethodGet, repoPath(repo, "contents/"+strings.Join(segs, "/")), nil, &entries); err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type == "file" && e.Name != "" {
			out = append(out, e.Name)
		}
	}
	return out, nil
}

// FileContents reads one file through the contents API.
func (c *GitHub) FileContents(ctx context.Context, repo model.Repo, path, ref string) ([]byte, string, error) {
	var out struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
		SHA      string `json:"sha"`
	}
	segs := strings.Split(strings.Trim(path, "/"), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	p := repoPath(repo, "contents/"+strings.Join(segs, "/"))
	if ref != "" {
		p += "?ref=" + url.QueryEscape(ref)
	}
	if err := c.restJSON(ctx, http.MethodGet, p, nil, &out); err != nil {
		return nil, "", err
	}
	if out.Type != "file" {
		return nil, "", fmt.Errorf("%s in %s is a %s, not a file", path, repo, out.Type)
	}
	if out.Encoding != "base64" {
		return nil, "", fmt.Errorf("%s in %s: unexpected encoding %q", path, repo, out.Encoding)
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(out.Content, "\n", ""))
	if err != nil {
		return nil, "", fmt.Errorf("%s in %s: %w", path, repo, err)
	}
	return data, out.SHA, nil
}
