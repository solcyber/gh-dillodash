# Authentication and permissions

dillodash is a `gh` extension: it resolves the token exactly the way the
GitHub CLI does. `GH_TOKEN` or `GITHUB_TOKEN` in the environment
(`GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN` for a GitHub
Enterprise Server host) wins; otherwise it is the account `gh auth login`
stored (`gh auth status` shows it, `gh auth switch` changes it). It never
reads a token from its config or from a file, and it never writes one.
`gh dillodash config check` prints where the token came from, warns when
an environment variable is overriding the `gh` login, and probes what the
token can read.

That override is worth knowing on a shared host: a `GITHUB_TOKEN` exported
by direnv in a project directory, by CI, or by a shared shell profile
silently wins over your own login. To run as yourself, unset it or export
your own token: `GH_TOKEN=<your token> gh dillodash`.

The host comes from `[github] host` in the config; when that is unset,
from `$GH_HOST`, then `gh`'s default host, then `github.com`.

## What the token must be able to do

GitHub's API does not authenticate with SSH keys; those only cover git push
and pull. A `gh auth login` through the browser gives an OAuth token with
the `repo` scope, which covers everything below. If your organization
requires fine-grained personal access tokens (`gh auth login --with-token`
with one), create it with:

| Setting | Value |
|---|---|
| Resource owner | your organization (not your personal account, or the repos 404) |
| Repository access | every repo in `[reviews] repos` and, for `release_pr`, every release repo; for `waiting_runs`, every repo in its `repos`, or every repo of the organization with `repos = "auto"`; for `promote`, every repo in its `repos` |
| Pull requests | **Read and write**: the dashboard, reviews, approval comments |
| Issues | **Read and write**: the issues section, issue comments, tagging, labels (`L`), assignees (`S`), close and reopen (`Z`), the handoff to an agent (`H`), and the window and release commands, which are comments. Without it the dashboard shows PRs only and says so on the warn line |
| Actions | **Read**: the CI column, see below; the deploy state of merged releases; the waiting runs |
| Contents | **Read**: commit data, the diff viewers, and each `[reviews] repos` repo's `CODEOWNERS` on its base branches (for the `no review needed` section, read with the branch's rules) |
| Metadata | Read (added automatically); `release_pr` discovery reads the org's repos and rulesets with it |
| Environments | **Read**, for `waiting_runs` with `repos = "auto"`: it finds the repos whose environments need a reviewer. A repo whose environments the token cannot read is skipped |
| Commit statuses | Read, only if some CI posts classic statuses; harmless to include |

Merging, approving deployments and acting on runs need more, on the repos
where you use `M`, `D`, `X` and `P`:

| Setting | Value |
|---|---|
| Contents | **Read and write**: `M` merges through GitHub's merge endpoint; the release-now dispatch on the window's manifest repo is a contents write there too |
| Deployments | **Read and write**: `D` approves the environment deployments waiting on a merge or on a waiting run; `X` rejects one |
| Actions | **Read and write**: `X` re-runs and cancels a run (reading its log is Actions read); `X` runs a listed workflow with `workflow_dispatch` |
| Contents | **Read and write** on a repo `X` fires a `repository_dispatch` event on |
| Pull requests | **Read and write** (as above): request changes and dismissing your own approval are review writes too |
| Contents and Pull requests | **Read and write** on a `promote` repo, for `P`: it opens the promotion PR (a branch and a commit), merges it, and creates or moves the `go/<N>` and `hold/<N>` tags |
| Members (organization) | **Read**, only with `[github] approvers_team`: dillodash checks the posting login is in the team before it posts a release, window or plan command; without it dillodash warns and posts unchecked, and with `approvers_team_strict = true` it refuses to post |

Without them GitHub answers `403 Resource not accessible by personal access
token`, and `M`, `D`, `X` and `P` name the permission to add.

Updates read `solcyber/gh-dillodash`'s releases on github.com with the
`gh` login for github.com (any token, or none: the repository is public)
and verify the download with `gh attestation verify`, which reads the
same repository's attestations.

`gh dillodash config check` prints the token's role in each review repo
(`write: yes (ADMIN)`, `write: NO (READ)`), which GitHub reports with the
list query at no extra cost, and fails when every review repo is
read-only: a wrong `gh` account or a read-only collaborator shows up
there instead of as a 403 on your first `A`. It cannot see further than
the role: a fine-grained token reports no role at all (`write: not
reported`), a token with push but without Pull requests: write still
403s on approve, deployment approval needs Deployments write, and branch
protection or a ruleset can still refuse a merge.

## Why "Actions" and not "Checks"

GitHub offers no Checks permission for fine-grained tokens (only GitHub
Apps have one), so the GraphQL check rollup is invisible to them. dillodash
detects that and reads CI from the Actions API (workflow runs by head
commit) instead, which `Actions: read` covers; the release PRs of the
`release_pr` workflow go through the same fallback as the pull requests section. A
token that can read the rollup directly, such as a classic token or the
`gh` OAuth token, uses it and never touches the fallback. A repo where the
Actions call is refused (401, 403, 404) is left alone until the next
manual refresh (`r`), which re-tries it; a transient failure keeps the
last known result and is re-tried on the next refresh.

## GitHub Enterprise Server

Set `[github] host = "ghe.example.com"` and sign in to it:
`gh auth login --hostname ghe.example.com`. REST, GraphQL and the browser
URLs follow the host.

## Rate limits

A refresh costs a handful of GraphQL points (one query per group of four
repos) plus, while CI is in flight and the rollup is hidden, one Actions
call per open PR. A repo with too many open PRs and checks for GitHub to
answer in one request is read in parts instead: one query for its issues
and PR numbers, then one for every ten PRs. The review-request searches
are read the same way when they are too heavy: which PRs they match first,
then rows only for the PRs nothing else already reads. The default five-minute interval keeps well inside the
hourly budget; the header shows the remaining points as a meter. When
GitHub does rate-limit the token, dillodash pauses refreshing until the
window resets, says so on the status line, and resumes by itself; `r`
waits too rather than hammering the wall. A secondary (abuse) limit,
which GitHub may answer without a reset time, pauses for at least a
minute, as GitHub asks.

## Security notes

- Tokens are per person. Do not share one between approvers: the audit
  trail of who approved is only meaningful when the commenter is the human
  who decided. For the same reason dillodash refuses to start, and
  `config check` fails, when the signed-in login is one of `[bots] logins`
  or ends in `[bot]`: it would post every review, comment and merge as the
  bot. The message names the token source to fix (`unset GH_TOKEN`, or
  `gh auth switch`).
- dillodash does only what the keys say, and every write asks first:
  - **reviews and comments:** `A` (an approving review, or a dismissal of
    your own, or a request for changes), `C`, `T`, and the commands
    posted as comments (`/release-now`, `/attend`, `/release`,
    `/window-cancel`, `/approve`), with a `repository_dispatch` to the
    manifest repo for `/release-now`;
  - **merges:** `M`;
  - **deployments:** `D` approves them; `X` rejects one;
  - **runs:** `X` re-runs or cancels one, or starts a listed workflow;
  - **issues:** `L` labels, `S` assignees, `Z` close or reopen, `H` the
    handoff to an agent;
  - **promotion** (`P`, only in a `promote` repo): a branch, a commit
    and the promotion PR, its merge, and the `go/<N>` or `hold/<N>` tag.

  It never pushes to a branch you work on, never deletes a branch, and
  writes nothing on its own: a refresh only reads.
- The config is not a secret. Keep it readable by you anyway; it names
  your repos.
