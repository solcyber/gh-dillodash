package ghapi

import (
	"fmt"
	"strings"
)

// The rateLimit block every list-shaped query carries for the header
// meter.
const rateLimitField = "rateLimit { limit remaining resetAt cost }"

// listIssuesField is a repo's open issues as the list reads them.
const listIssuesField = `issues(states: OPEN, first: 100,
         orderBy: {field: UPDATED_AT, direction: DESC}) {
    totalCount
    nodes {
      number title updatedAt createdAt
      author { login }
      labels(first: 6) { nodes { name } }
      assignees(first: 3) { nodes { login } }
      comments { totalCount }
    }
  }`

// listPRsArgs selects the open PRs the list shows: the newest hundred.
const listPRsArgs = `states: OPEN, last: 100,
               orderBy: {field: CREATED_AT, direction: ASC}`

// listRepoFragment carries the list query's fields: the viewer's
// repository permission (for config check), open issues and open PRs
// with their head commit's check rollup.
const listRepoFragment = `
fragment ListRepo on Repository {
  viewerPermission
  ` + listIssuesField + `
  pullRequests(` + listPRsArgs + `) {
    totalCount
    nodes { ...ListPR }
  }
}
` + listPRFragment

// listPRFragment is a list row's PR: the review state (each approval's
// commit, so a stale one shows; latestReviews for a dismissed one; the
// count of review requests pending), the merge state, and the head
// commit's check rollup. The repo-list query and the review-request
// search both read it.
const listPRFragment = `
fragment ListPR on PullRequest {
  number title isDraft reviewDecision updatedAt createdAt headRefName
  headRefOid baseRefName additions deletions mergeable mergeStateStatus
  autoMergeRequest { enabledAt }
  author { login __typename }
  labels(first: 10) { nodes { name } }
  latestOpinionatedReviews(first: 20) {
    nodes { databaseId author { login } state submittedAt commit { oid } }
  }
  latestReviews(first: 20) {
    nodes { author { login } state submittedAt }
  }
  reviewRequests { totalCount }
  commits(last: 1) {
    nodes {
      commit {
        committedDate
        statusCheckRollup {
          state
          contexts(first: 50) {
            totalCount
            nodes {
              __typename
              ... on CheckRun { name status conclusion startedAt checkSuite { workflowRun { workflow { name } } } }
              ... on StatusContext { context state description }
            }
          }
        }
      }
    }
  }
}`

// listQuery is the GraphQL text for n repos: aliases r0..r(n-1), each
// with its own $o%d/$n%d owner and name variables.
func listQuery(n int) string {
	return aliasedQuery(n, "r", "{ ...ListRepo }") + listRepoFragment
}

// lightListQuery is the first half of the split read of one repo (alias
// l0): the list query with each open PR reduced to its number. GitHub
// ends a request after about ten seconds, and a hundred PRs' reviews and
// check contexts in one request can take longer than that.
func lightListQuery() string {
	return aliasedQuery(1, "l", `{
    viewerPermission
    `+listIssuesField+`
    pullRequests(`+listPRsArgs+`) {
      totalCount
      nodes { number }
    }
  }`)
}

// listRowsQuery is the second half: the PRs numbered $x0..$x<k-1> of one
// repo as list rows, one alias each (q0..), under the repository alias
// p0. state tells a PR that closed since the light list apart.
func listRowsQuery(k int) string {
	var vars, fields strings.Builder
	for i := range k {
		fmt.Fprintf(&vars, ", $x%d: Int!", i)
		fmt.Fprintf(&fields, "    q%d: pullRequest(number: $x%d) { state ...ListPR }\n", i, i)
	}
	return "query($owner: String!, $name: String!" + vars.String() + ") {\n  " + rateLimitField +
		"\n  p0: repository(owner: $owner, name: $name) {\n" + fields.String() + "  }\n}\n" + listPRFragment
}

// aliasedQuery builds "query($o0: String!, $n0: String!, ...) {
// rateLimit {...} <prefix>0: repository(owner: $o0, name: $n0) <body>
// ... }".
func aliasedQuery(n int, prefix, body string) string {
	var decl, aliases strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			decl.WriteString(", ")
		}
		fmt.Fprintf(&decl, "$o%d: String!, $n%d: String!", i, i)
		fmt.Fprintf(&aliases, "\n  %s%d: repository(owner: $o%d, name: $n%d) %s",
			prefix, i, i, i, body)
	}
	return fmt.Sprintf("query(%s) {\n  %s%s\n}\n", decl.String(), rateLimitField, aliases.String())
}

// Fortress mode: each repo's newest branches, default-branch commits and
// open PRs, in one aliased query per refresh.
const fortressFields = `{
    branches: refs(refPrefix: "refs/heads/", first: 100,
      orderBy: {field: TAG_COMMIT_DATE, direction: DESC}) {
      totalCount nodes { name target { ... on Commit { committedDate } } } }
    defaultBranchRef { name target { ... on Commit { history(first: 30) {
      nodes { oid messageHeadline committedDate } } } } }
    open: pullRequests(states: OPEN, first: 50,
                       orderBy: {field: CREATED_AT, direction: DESC}) {
      nodes { number title isDraft createdAt baseRefName headRefName
              reviewDecision author { login } } } }`

// fortressQuery is the GraphQL text for n repos: aliases f0..f(n-1).
func fortressQuery(n int) string {
	return aliasedQuery(n, "f", fortressFields)
}

// issuesWithLabelQuery generalizes the maintenance-window manifest
// query: open issues carrying a label, with their last 100 comments.
const issuesWithLabelQuery = `
query($owner: String!, $name: String!, $label: String!, $first: Int!) {
  repository(owner: $owner, name: $name) {
    issues(states: OPEN, first: $first, labels: [$label],
           orderBy: {field: UPDATED_AT, direction: DESC}) {
      totalCount
      nodes {
        number title body state updatedAt createdAt
        author { login }
        labels(first: 10) { nodes { name } }
        comments(last: 100) {
          totalCount
          nodes { databaseId author { login } createdAt body }
        }
      }
    }
  }
}`

// issueBodiesWithLabelQuery is issuesWithLabelQuery without the
// comments: for a reader of the issue bodies alone (the release leases),
// a hundred comments an issue is most of the answer's size and cost.
const issueBodiesWithLabelQuery = `
query($owner: String!, $name: String!, $label: String!, $first: Int!) {
  repository(owner: $owner, name: $name) {
    issues(states: OPEN, first: $first, labels: [$label],
           orderBy: {field: UPDATED_AT, direction: DESC}) {
      totalCount
      nodes {
        number title body state updatedAt createdAt
        author { login }
        labels(first: 10) { nodes { name } }
      }
    }
  }
}`

const prCommentsQuery = `
query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      comments(last: 100) { nodes { databaseId author { login } createdAt body } }
    }
  }
}`

const issueDetailQuery = `
query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    issue(number: $number) {
      number title body createdAt updatedAt state
      author { login }
      labels(first: 10) { nodes { name } }
      assignees(first: 10) { nodes { login } }
      comments(last: 100) {
        totalCount
        nodes { databaseId author { login } createdAt body }
      }
    }
  }
}`

const usersQuery = `
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    assignableUsers(first: 50) { nodes { login name } }
  }
}`

// prHeadQuery is the smallest read that says whether a PR moved or was
// retargeted: the guards before a post ask it, not the whole detail.
const prHeadQuery = `
query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) { headRefOid state baseRefName }
  }
}`

const prDetailQuery = `
query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      number title body isDraft reviewDecision baseRefName headRefName
      headRefOid state additions deletions changedFiles updatedAt createdAt
      mergedAt mergeCommit { oid } mergeable mergeStateStatus
      autoMergeRequest { enabledAt }
      author { login }
      labels(first: 10) { nodes { name } }
      commits(last: 1) { nodes { commit { committedDate } } }
      latestOpinionatedReviews(first: 20) {
        nodes { databaseId author { login } state submittedAt commit { oid } }
      }
      latestReviews(first: 20) {
        nodes { author { login } state submittedAt }
      }
      reviewRequests { totalCount }
      comments(last: 100) {
        totalCount
        nodes { databaseId author { login } createdAt body }
      }
      reviews(last: 50) {
        totalCount
        nodes { databaseId author { login } state submittedAt body }
      }
    }
  }
}`

// Application releases: every repo releases by an approved PR into the
// production branch. The branch names travel as variables — $prod and
// $stage for pullRequests(baseRefName:), $prodRef and $stageRef (their
// refs/heads/ forms) for ref(qualifiedName:). The 20 most recently
// updated open PRs into prod (a repo with more is warned about: Unlisted)
// plus the few most recently merged; one query per repo, so a slow repo
// cannot time out the others. openNums and mergedNums are the same two
// lists by number alone: GitHub nulls a PR's whole node when one of its
// fields fails, and the number at the same place names the PR, so
// relBasicQuery can read it again by its plain fields.
const releaseQuery = `
query($owner: String!, $name: String!, $prod: String!,
      $prodRef: String!, $stageRef: String!) {
  rateLimit { limit remaining resetAt cost }
  r0: repository(owner: $owner, name: $name) {
    nameWithOwner isArchived
    prod: ref(qualifiedName: $prodRef) { target { oid } }
    stage: ref(qualifiedName: $stageRef) { target { oid } }
    open: pullRequests(states: [OPEN], baseRefName: $prod, first: 50,
                       orderBy: {field: UPDATED_AT, direction: DESC}) {
      totalCount nodes { ...RelPR } }
    merged: pullRequests(states: [MERGED], baseRefName: $prod, first: 5,
                         orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes { ...RelPR } }
    openNums: pullRequests(states: [OPEN], baseRefName: $prod, first: 50,
                           orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes { number } }
    mergedNums: pullRequests(states: [MERGED], baseRefName: $prod, first: 5,
                             orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes { number } }
  }
}
fragment RelPR on PullRequest {
  number title body isDraft reviewDecision updatedAt createdAt
  headRefName headRefOid
  state mergeable mergeStateStatus mergedAt mergeCommit { oid }
  baseRefName additions deletions
  author { login }
  labels(first: 10) { nodes { name } }
  latestOpinionatedReviews(first: 20) { nodes { databaseId author { login } state submittedAt commit { oid } } }
  commits(last: 1) { nodes { commit { oid committedDate
    associatedPullRequests(first: 5) { nodes { number baseRefName mergedAt mergeCommit { oid } } }
    statusCheckRollup {
    state contexts(first: 50) { totalCount nodes { __typename
      ... on CheckRun { name status conclusion startedAt checkSuite { workflowRun { workflow { name } } } }
      ... on StatusContext { context state description } } } } } } }
}`

// relBasicFields is a release PR's plain fields: what a row stands on
// when GitHub would not answer for its full node (no checks, reviews or
// merge state; their absence is what the row says).
const relBasicFields = `number title body isDraft state updatedAt createdAt mergedAt
  headRefName headRefOid baseRefName mergeCommit { oid } author { login }
  labels(first: 10) { nodes { name } }`

// relBasicQuery reads the PRs numbered $n0..$n<k-1> of one repo by their
// plain fields, one alias each.
func relBasicQuery(k int) string {
	var vars, fields strings.Builder
	for i := range k {
		fmt.Fprintf(&vars, ", $n%d: Int!", i)
		fmt.Fprintf(&fields, "    p%d: pullRequest(number: $n%d) { %s }\n", i, i, relBasicFields)
	}
	return "query($owner: String!, $name: String!" + vars.String() + ") {\n" +
		"  r0: repository(owner: $owner, name: $name) {\n" + fields.String() + "  }\n}"
}

// refName is the refs/heads/ form of a branch name, for ref(qualifiedName:).
func refName(branch string) string { return "refs/heads/" + branch }
