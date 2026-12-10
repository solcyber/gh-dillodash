# The `promote` workflow

For repositories with a branch per tier: a feature PR lands on a **first
tier** (`dev`), a promotion PR carries it to a **staging tier** (`stage`),
where the unit gets a `go/<N>` or `hold/<N>` tag, and the release PR
carries the go units to **production** (`main`). Each push to a tier
branch runs that tier's deploy.

The [`release_pr`](release-pr.md) workflow covers the last hop. This one
covers everything before it. Each change gets one row from the moment it
merges into the first tier until it reaches production. The row says
where the change is and what its tier's deploy did. `P` moves the change
one tier on, and `D` approves the deploy its tier waits on.

```toml
[workflows.promote]
enabled = true
repos = ["acme/web-portal", "acme/db-migrations"]
tiers = ["dev", "stage", "main"]       # first, staging, production
first_tier_reviews = "open"            # every open PR into dev joins the list
```

## Configuration

| Key | Default | Meaning |
|---|---|---|
| `enabled` | `false` | Turn the workflow on. |
| `repos` | every `[reviews]` repo | The branch-per-tier repos, as `"owner/name"`. A repo in neither `[reviews] repos` nor `requested_repos` is a warning: its open first-tier PRs would not be listed. |
| `tiers` | `["dev", "stage", "main"]` | The three branches in order: first, staging, production. Staging and production should match `release_pr`'s `staging_branch` and `production_branch` (a warning says when they don't). |
| `first_tier_reviews` | `"requested"` | Which open PRs into the first tier the pull requests section lists for a repo in `requested_repos`. `"requested"` lists the PRs that ask for your review, that you reviewed, or that you opened, like any requested repo. `"open"` lists every open, non-draft PR into the first tier that a GitHub App (dependabot and the like) didn't open, whether or not a review was requested. An agent's account counts, even when `[bots]` lists it: its PRs are the ones that never ask for a review. A repo in `[reviews] repos` already lists every PR. |
| `lookback_days` | `14` | How far back the merged PRs are read (1 to 90). A change merged into the first tier earlier than this and never promoted drops off the list. |
| `no_runner_after_secs` | release_pr's, else `600` | A tier deploy run unchanged this long gets one jobs read; a job no runner has picked up reads `stage no runner · 30m`. `0` turns it off; floor 60. |
| `go_tag_prefix`, `hold_tag_prefix` | `release_pr`'s, else `"go/"`, `"hold/"` | A staging unit's tags. |
| `tag_by_hand` | `false` | `true` lets `P` tag an untagged staging unit `go` or `hold`, for repos where no automation tags the units once their staging deploy succeeds. Off, `P` only flips a unit's tag. |
| `branch_prefix` | `"promote/"` | A promotion branch is `<prefix><number>-<staging tier>`, for example `promote/206-stage`. |
| `approval_comment` | `"dillodash: approved {workflow} run {run} in {repo}"` | The comment GitHub records with a deployment `D` approves from a promote row. |
| `backmerge_title` | unset | A regular expression, for example `"^Back-merge"`. A PR whose title matches is a back-merge and isn't listed, whatever its branch or commits. Back-merges made straight from the tier branch, or through a side branch, are found without it; set it when a team cherry-picks its back-merges. |

### Why `"open"` and not "needs my review"

GitHub marks a PR as needing review only when a branch rule requires an
approval, or a `CODEOWNERS` file names a reviewer. Many first-tier branches
have neither, so a PR that needs a person's eye in practice (an agent's PR,
a migration) never asks for it, and `requested` never lists it. `"open"`
lists all of them. The cost is a busier list, which is the point on a repo
whose first tier is where review happens.

## What you see

![The promote section: each change on its way to production, where it is (on dev, in a promotion PR, on stage with its go or hold tag) and what its tier's deploy did](../shots/promote.png)

The **`promote` section** sits under the releases. It has one row per
change, the changes furthest along first:

- **Columns.** The change's PR number, the repo, where it is, its tier's
  deploy, who opened it, how long it has been on its tier, and the title.
  The number is the first-tier PR's. A staging unit with no first-tier PR
  in view uses its own number.
- **Where it is:**
  - `on dev`: merged into the first tier, not yet promoted.
  - `→ stage #912 · ready`: an open promotion PR carries it. The suffix is
    GitHub's merge state: `ready`, `checks`, `behind`, `conflicts` or
    `draft`.
  - `stage · awaiting deploy` or `stage · awaiting tag` (neutral: the
    automation tags it), `stage · deploy failed`, `stage · deploy
    canceled`, `stage · hold`, `stage
    · go` (green), or `stage · go · after #905`. The last means a unit
    ahead of it isn't go, so the release cut stops there. With
    `tag_by_hand = true` an untagged unit is `stage · untagged` (gold).
- **The deploy chip.** The newest run of each workflow on the tier's
  commit, summed up: `dev ✓`, `stage deploying`, `stage waits · D`
  (gold), `stage no runner · 30m` (a job queued past promote's
  `no_runner_after_secs`, release_pr's by default, that no runner has
  picked up; the turn names the runner labels it asks for), `stage ✗
  <workflow>`, `stage canceled <workflow>` (the deploy was canceled and
  nothing redeploys it by itself: re-run it, or push a new commit), or
  nothing when no run is on the commit (a repo deployed
  by something other than Actions). Only the branch's own runs count: a
  pull request's runs (a release PR from staging has the same head
  commit) and GitHub's dynamic runs are left out, except Pages, which is
  a deploy. A canceled or skipped run gives way to an older run of the
  same workflow that did something (a deploy on `workflow_run` skips
  every job for a PR's CI, and that must not read as the tier's deploy
  passing).
- **The header** counts `N to promote`, gold with `, M deploy waits (D)`.
- Enter opens the first-tier PR, or the promotion PR while it is open. `o`
  and `y` open or copy its URL. `/` matches the repo, the number, the
  title, the author, the tier and the tag.

A change reaches production when its staging unit's commit is no longer
ahead of production. It then leaves the list.

Back-merges (staging or production merged back into a lower tier) are
not changes, and aren't listed:

- **Straight from the tier branch:** a PR whose head is the staging or
  production branch.
- **Through a side branch,** the usual fix when the direct form
  conflicts. A back-merge brings the lower tier nothing of its own: its
  own commits carry a later tier's merge commits (staging or production
  PRs merged back down), and every other one is a merge commit or already
  in one of those merges' history. That is checked once per PR, with the
  ancestry reads the workflow keeps for good, never against a branch
  that moves. A change that merely touches a later tier stays listed: a
  branch cut from production, one that merged staging in to settle a
  conflict, a hotfix opened into staging first. So does any PR whose
  commits can't be read, or with more than 60 commits of its own that
aren't merges, or 250 or more in all (GitHub lists no more). A
  promotion of the whole first tier is never taken for one.
- **By title,** when `backmerge_title` is set.

A `go` unit behind an untagged back-merge on staging, direct or through
a side branch, says so: `stage · go · after back-merge #307`.

### How a change is followed

- **First tier to staging.** A staging PR carries a first-tier PR when it
  references it: `#206` in its title or body, or `web#206` /
  `acme/web#206` naming the same repo. Another repo's `acme/other#206`
  doesn't count, and `#2060` is not `#206`. When several staging PRs
  reference one change, the surest wins: the branch `P` creates
  (`promote/206-stage`), then a title starting `Promote #206`, then
  `#206` anywhere in the title (`Stage: thing (#206)`), then the body
  alone (`dev #206`); among equals, a merged PR before an open one, then
  the earliest. So a "follow-up to #206" in a body never takes #206 from
  a PR that names it in its title, and a body mention still links when
  nothing surer does. The other side of that: a promotion that names its
  change only in the body loses it to a later staging PR whose title
  names it (`Stage: fix the regression from #206`); name the change in
  the title of a promotion you open by hand. A whole-tier promotion (a staging PR whose head is
  the first tier itself) carries every first-tier PR whose merge commit
  is on its head's history. dillodash asks GitHub's compare for that and
  keeps the answer.
- **A bot's twin.** A bot that opens the same update into each tier
  names the branches alike (`deps/npm/dev/lib-2` and
  `deps/npm/stage/lib-2`). When no staging PR names a first-tier PR, a
  staging PR by the same author, opened within six hours of it, whose
  branch is the first-tier PR's with the first tier's path segment
  changed to staging's carries it; of several, the one opened nearest.
  The window keeps an older update on a reused branch name from
  claiming a newer one. The branch's first segment never counts: `dev/x`
  is not a twin of `stage/x`.
- **By the files.** Staging takes changes as new commits (a squash, a
  cherry-pick), so a first-tier merge commit never becomes an ancestor
  of staging. A first-tier PR that no staging PR names is not listed
  when staging already holds its files: every path it changed reads on
  staging's tip as the PR left it, or as the first tier's tip reads it
  when that tip contains the PR (a later change to the same file that
  went to staging too). When production's tip reads the same, it counts
  as released. A PR with no net change (a back-merge of what the tier
  already holds) has nothing to promote and isn't listed. A file that
  reads as missing after the change counts only when the change deleted
  it: GitHub answers the same for a submodule or a commit it can't
  read. The same reading answers a body that names a change it leaves
  out (`#206 is not part of this unit`): a body mention alone, in a
  merged staging PR, does not carry a change when staging's tip still
  holds, on every path the change touched, what the first tier held
  before it. An open staging PR's body link stands. Anything not proven
  stays where the links put it: a PR with more changed files than one
  read returns or with a rename, a file not read, or a tip not known.
- **Staging to production.** A staging unit is the commit its PR left on
  staging (the merge or squash commit). The unit's tag is
  `go/<staging PR number>` or `hold/<staging PR number>`, as the release
  cut reads it.

## `P`

![P on a staging unit: flip its tag, go for the next release cut or hold to keep it on stage](../shots/promote-tag.png)

`P` on a change moves it one tier on. What that means depends on where
the change is.

| Where | `P` does |
|---|---|
| `on dev` | **Opens the promotion PR.** It reads the change's merge commit and checks each file against the staging head. A file is taken when staging still has what the first tier had before the change, or already has the result. Any other file is a conflict, and `P` refuses with the files named: promote what the change depends on first, or promote it by hand. Nothing is merged three-way. After a confirm, `P` creates `promote/<N>-stage` from the staging head, commits the change there in one commit that GitHub signs (`createCommitOnBranch`, so a signed-commits rule holds), and opens the PR `Promote #N to stage: <title>`. If the commit fails, the branch is deleted again. If the branch already exists, `P` says so and writes nothing. |
| `→ stage` | **Merges the promotion PR** once GitHub says it can (`ready`), with `[merge] methods` for the repo and the staging branch. It re-reads the PR first and refuses one whose base is no longer staging; the confirm names the PR's title. A squash is given the subject `<PR title> (#N)`, so the unit and its tag are still found by number. `checks`, `behind`, `conflicts` and `draft` are said, not forced. The merge's push deploys staging. |
| `stage · awaiting deploy` | **Says how it gets its tag, and writes nothing.** Tagging is automatic: an automation tags a unit `go/<N>` once its staging deploy succeeds, or `hold/<N>` when its staging PR is labeled `hold`, and keeps an unapproved release PR on the go-tagged cut. The chip is neutral while the deploy runs (`awaiting deploy`) and once it passed (`awaiting tag`, the tag follows within minutes, after every unit ahead of it); `deploy failed` when it failed, which stops the cut there until the unit is fixed or its PR labeled `hold`. |
| `stage · go`, `stage · hold` | **Flips the tag.** A menu offers the other tag alone: `hold/<N>` (keep it on stage) for a go unit, `go/<N>` (release it with the next cut) for a hold unit. Before a go, the confirm says what staging's deploy of the unit did, and asks again unless it passed. Then a tag message (prefilled), and a last confirm, which names the unit's title. Right after it, `P` re-reads the unit's tags: when they are no longer what the list showed, it writes nothing and says what the unit carries. The flip puts the new tag on, then deletes the other one; a unit that carries both reads held, as the release cut reads it, so a flip that stops halfway never releases a unit, and `P` again finishes a flip to go. The tag is annotated, on the unit's commit, with "Tagged with dillodash by <you>." in its message. If the tag is there already when it is written (the automation got there first), `P` re-reads the unit's tags and says which it carries, instead of failing. A write whose answer is lost (a timeout, a 5xx) re-reads them too: landed, the flip goes on; not, the status line says what the unit carries. A go unit's menu title says the last hop: the unit ahead of it that holds the cut, the open release PR (approved: it waits for the next cut, since an approved release is not re-cut; not approved: the auto-cut follows), or the next cut. |
| with `tag_by_hand = true` | **Tags the unit by hand**, for repos no automation tags: an untagged unit is `stage · untagged` (yours to act on), and `P` offers `go/<N>` and `hold/<N>` on it too. |

Every `P` write passes `allowed_repos`, which refuses it outside the
list, and a `[bots]` login makes nothing: dillodash acts only as a
person. `approvers_team` is not asked, because these steps are below
production and the branch rules decide who may take them. A newer
installed release is offered first. The release itself keeps its own rules (`release_pr`, the
maintenance window).

## `D`

`D` on a change row approves the deploy its tier waits on. It finds the
runs on the tier's commit that wait on an environment, offers a choice
when there are several, and reads the environments again. It then
approves the ones you can approve (GitHub's `current_user_can_approve`,
which counts a team you are in) after a confirm, with `approval_comment`.
An environment you can't approve is named, not tried. While a change sits
in a promotion PR, `D` says that its checks are on the PR.

## Refresh and cost

Each refresh costs:

- **Four GraphQL searches** for all the repos together, sent side by
  side: PRs merged into the first tier since `lookback_days`, PRs merged
  into staging and into production since then, and open PRs into
  staging. Each search names every repo (`repo:` once per repo; repos
  whose names would make it longer than GitHub allows split into more
  searches) and reads 100 a page until it has every match, up to
  GitHub's 1000. When a search matches more than that, one more request
  counts each repo's matches, and only the repos that came back short
  are read again on their own (a few at a time, up to 200 each); a repo
  with more than 200 is a warning. A first-tier change that no staging PR carried but a
  production PR names (`#N`: a hotfix cherry-picked straight to
  production) counts as released and is not listed.
- **Only what merged since the last search.** The merged PRs are kept
  between refreshes: after the first load, a refresh searches only what
  merged since its last search (an hour back, for GitHub's search index
  to catch up), adds it to what it keeps, and drops what fell out of
  `lookback_days`. A repo's merged PRs are read whole again every hour,
  after its whole read failed, and on `r`; a repo that keeps failing is
  named on the warn line each refresh, and the other repos keep their
  short reads. The open PRs into staging are read whole every refresh.

Then, for each repo:

- **One compare** of production and staging.
- **Two tag listings.** The compare and the tags are shared with the
  releases workflow within one refresh, and sent with the last ETag: an
  unchanged answer costs no rate limit.
- **The runs on each listed change's tier commit.** A commit whose runs
  have all finished and passed is cached for 15 minutes; one with a
  failure is read every refresh (an unchanged answer is free), so a
  "re-run failed jobs" that passes clears the ✗ on the next refresh. `r`
  reads every commit's runs again.
- **An ancestry compare** for each first-tier PR that only a whole-tier
  promotion can carry, once per pair (the answer never changes), all of a
  refresh's new pairs at once.
- **A PR's commit list** for each PR that no `#N` places (a first-tier
  PR no staging or production PR names, a staging PR no first-tier PR
  links to), to tell a side-branch back-merge. It's read once per head
  and kept, all of a refresh's new ones at once. A suspect (one whose
  commits carry a later tier's merge commit) costs an ancestry compare
  per commit of its own that isn't a merge, once, kept for good. A read
  that fails leaves the PR listed and is asked again next refresh.
- **The changed paths and file versions** of each first-tier PR that no
  staging PR names, or that only a body names (the files proof, above):
  its paths once (ten PRs a request), then the file versions at its merge
  commit, its merge commit's parent and staging's and production's tips
  (a hundred a request). Staging's and production's tips come from the
  compare above. A merged PR's paths and a file at a commit never
  change, so they are kept while the PR is in view, and when staging
  moves only the versions at its new tip are read. The first tier's tip
  is read (conditionally) once a refresh, and only when a proof needs it.

The repos are read side by side, and the workflow starts beside the
dashboard's list rather than after it. Nothing else waits for it: the
pull requests section, the releases and their CI land on the same refresh
without waiting on promote's reads. A shorter `lookback_days` means fewer search
pages on the first load. The ancestry answers and commit lists kept are
those of the PRs still in view.

A repo that can't be read keeps its last rows, with a warning. A rate
limit pauses the workflow with the rest of the dashboard.

## Permissions

The token needs these grants on every repo in `repos`:

- **Contents read, Pull requests read and Actions read** to list.
- **Contents read and write** to create the branch, the commit and the
  tags.
- **Pull requests read and write** to open and merge the promotion PR.
- **Deployments read and write** for `D`.

See [auth.md](../auth.md).
