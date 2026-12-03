# The `failed_runs` workflow

For work that reaches its base branch through a workflow instead of a pull
request: a lander that checks a pushed branch, moves it onto the base
branch and deletes it. When such a run fails there is no PR to carry the
red check, so the failure used to sit unseen on the Actions page. With
this workflow on, each branch whose newest run of a followed workflow
failed gets a row, on your turn, for as long as the branch exists.

```toml
[workflows.failed_runs]
enabled = true
# every_secs = 300

[[workflows.failed_runs.follow]]
repo = "acme/infra"
workflow = "lander.yml"
branch_glob = "land/*"
# lookback_hours = 48
```

Repeat the `[[workflows.failed_runs.follow]]` table once per workflow. No
bot protocol is involved: the rows come from GitHub's Actions runs and the
repo's branches.

A branch that lives on, such as `main`, can be followed the same way: a
`branch_glob` with no `*`, `?` or `[` names that one branch. Its row shows
while main's newest run of the workflow is a failure, and the next run that
passes clears it, so an old failure never sits on the dashboard once main
is green again.

```toml
[[workflows.failed_runs.follow]]
repo = "acme/infra"
workflow = "checks.yml"
branch_glob = "main"        # main only, not every branch whose name starts with main
# lookback_hours = 48
```

## Configuration

| Key | Default | Meaning |
|---|---|---|
| `enabled` | `false` | Turn the workflow on. With no `follow` entry it stays off, with a warning. |
| `every_secs` | `300` | How often the runs and branches are read. The floor is 60; a lower value warns and uses 60. |
| `follow.repo` | | The repo, `"owner/name"`. Any readable repo, not only a review repo. |
| `follow.workflow` | | The workflow file's name (`lander.yml`), not its path. |
| `follow.branch_glob` | | The branches to follow, as a `path.Match` pattern: `*` does not cross a `/`. Its fixed prefix (`land/` in `land/*`) is what the branches are read under. A pattern with no metacharacter (`main`) is that one branch, matched exactly. |
| `follow.lookback_hours` | `48` | Read the runs created in the last this many hours. At least 1. |

## Which branch a run belongs to

A run belongs to its own branch when that branch matches `branch_glob`.
A run started by `repository_dispatch` or `workflow_dispatch` runs on the
default branch, so for those dillodash looks for the branch in the run's
title: the first word of the title (quotes, backticks and brackets
stripped) that matches the glob. Give such a workflow a `run-name` that
names the branch, for example
`run-name: land ${{ github.event.client_payload.branch }}`. Any other run's
title is a commit headline, which may mention any branch, so it is never
read. A run that names no matching branch is not followed.

A `branch_glob` that names one branch reads only the runs on that branch,
so a dispatched run on the default branch that names it in its title is
not seen there; follow such runs with a glob.

A pull request run from a fork belongs to no branch here: the fork's
branch may share a name with one of the repo's own (`main`), and its
result says nothing about the repo's branch.

## What you see

![The failed runs section: a branch whose newest lander run failed stays on your turn until the branch is deleted or a newer run on it passes](../shots/failed-runs.png)

- **The `failed runs` section** sits after the deployments and before the
  maintenance window, one row per branch: the run number, the repo (when
  more than one repo is on the dashboard), a chip with how the run ended,
  the branch, the workflow, who started the run, its age, and its title.
- **A row** is the branch's newest run in the lookback, when that run
  completed with `failure`, `timed_out` or `startup_failure` and the branch
  still exists. A canceled, skipped or neutral run is not a failure. A newer
  run on the branch that is still in progress hides the row (someone is on
  it); one that passes clears it.
- **Your turn.** Every row joins `your turn` with `o  open the failed run`,
  and the header counts `1 failed run`. `o` and `Enter` open the run on
  GitHub; a run link on another host is never opened, the run's page is
  built from its id instead.
- **A read that fails** keeps the entry's last rows and warns, naming the
  permission a 403 points at (Actions: Read and Contents: Read). A rate
  limit keeps the whole last answer.

## Requests

Each follow entry costs two reads every `every_secs`: the workflow's newest
runs (`actions/workflows/<file>/runs`, a page of 100; the next page, up to
three, only while a page ends inside `lookback_hours`; for a `branch_glob`
that names one branch, that branch's runs only, one page, with
`?branch=<name>`, so the runs of a busy workflow's other branches never
push its newest run out of reach) and the branches
under the glob's fixed prefix (`git/matching-refs/heads/<prefix>`). Entries
in one repo with the same prefix share the branch read, and a branch two
entries match is listed once. Three full pages inside the lookback warn
that older runs went unread (lower `lookback_hours`). Between reads the dashboard shows the last
answer and makes no call. The reads are conditional, so an unchanged answer
costs no rate limit.

## `config check`

The `failed_runs` line names how many workflows are followed, where, and
the interval. Each entry's runs and branches are read once: a workflow
file that does not exist (yet) or that the token cannot read is a warning,
and so is a branch read the token is refused. Neither fails the check.
