# The `deployments` workflow

For environments whose newest deployment stays meaningful for days: a
review app, a distribution or store environment, anything that can sit in
a `waiting` or `in_progress` state long after the run that created it has
finished. dillodash follows a deploy only while its run is live, so such a
deployment used to drop out of view without a trace. With this workflow on,
each followed environment gets a row for as long as you follow it, with no
timeout, and a row whose deployment has said nothing for too long is
flagged and becomes yours to look at.

```toml
[workflows.deployments]
enabled = true
# every_secs = 900
# stale_after_hours = 48

[[workflows.deployments.follow]]
repo = "acme/app"
environments = ["beta", "release"]

[[workflows.deployments.follow]]
repo = "acme/web-portal"
environments = ["preview"]
```

Repeat the `[[workflows.deployments.follow]]` table once per repo. The
environments are named as GitHub shows them on the repo's Environments
page. No bot protocol is involved: the rows come from GitHub's deployments
API.

## Configuration

| Key | Default | Meaning |
|---|---|---|
| `enabled` | `false` | Turn the workflow on. With no `follow` entry it stays off, with a warning. |
| `every_secs` | `900` | How often the deployments are read. The floor is 60; a lower value warns and uses 60. |
| `stale_after_hours` | `48` | A deployment that has not finished, whose newest status (or the deployment itself, when it has no status) is older than this, is flagged. At least 1. |
| `follow.repo` | | The repo, `"owner/name"`. Any readable repo, not only a review repo. |
| `follow.environments` | | One or more environment names in that repo. An environment listed twice warns and is followed once. |

## What you see

![The deployments section: the newest deployment of each followed environment, its state, ref and newest status, flagged stale · 3d once it has said nothing for too long](../shots/deployments.png)

- **The `deployments` section** sits after the promote rows and before
  the maintenance window, one row per followed environment in the order of
  the config: the environment's name, the repo (when more than one repo is
  on the dashboard), a chip, the ref and short SHA that was deployed, who
  created the deployment, the age of its newest status, and that status's
  description (else the deployment's).
- **The chip** is the newest status's state: `success`, `failure` or
  `error`, `inactive`, and `queued`, `pending`, `in_progress` or `waiting`
  for one still on its way. A deployment with no status reads `no status`;
  an environment with no deployment yet reads `none`, with "no deployment
  to … yet" in place of the description.
- **Stale.** A deployment that has not finished (its newest status is
  `queued`, `pending`, `in_progress` or `waiting`, or it has no status)
  and whose newest status is older than `stale_after_hours` reads
  `stale · 3d` (gold), joins `your turn` with `o  open the stale
  deployment`, and the header counts `1 stale deployment`. A deployment
  that finished (`success`, `failure`, `error`, `inactive`) is never
  stale, however long its environment stays quiet. A row that is not
  stale is nobody's turn: it is there to look at, not to act on. A new
  status clears the flag at the next read.
- **`o`** opens the newest status's log or target link when it is on the
  GitHub host dillodash talks to (a run's log), else the environment's
  deployment history there. A status's links are whatever its creator
  wrote, so a link on another host is never opened by a key: `Enter`
  shows it, with where `o` goes. A deployment has no detail view in the
  dashboard.
- **A read that fails** keeps the environment's last deployment on its row
  and says why ("couldn't read: …"), and the refresh warns with the
  permission the token lacks (Deployments: Read).

## Requests

Each followed environment costs two reads every `every_secs`: the newest
deployment (`deployments?environment=<env>&per_page=1`) and its newest
status (`deployments/<id>/statuses?per_page=1`), or one read when there is
no deployment. Between reads the dashboard shows the last answer and makes
no call. The reads are conditional, so an environment whose deployment
hasn't moved costs no rate limit.

## `config check`

The `deployments` line names how many environments are followed, where,
the interval and the stale threshold. Each environment's newest deployment
is read once: a repo the token cannot read is a warning naming the
permission, and an environment with no deployment yet is a note (check the
name). Neither fails the check.
