# The `release_pr` workflow

For application repositories that release to production by one path: an
open pull request into the production branch, either `release/<date>` (the
cut on the staging branch) or `hotfix/<slug>`. A human's approving review
is the gate; the merge is the deploy; environments may wait for an
approval before deploying. dillodash is that human's console across every
such repository.

```toml
[workflows.release_pr]
enabled = true
repos = "auto"                  # every repo in `org` a ruleset named `ruleset` applies to
org = "acme"
ruleset = "release"
production_branch = "main"
staging_branch = "stage"
```

Or list the repos explicitly: `repos = ["acme/web-portal", "acme/etl-jobs"]`.
Discovery reads the org's repo list and each non-archived repo's rulesets
once a day (cached under `~/.cache/dillodash/`); a repo appears by itself
the day after it is enrolled, or at once after the cache file is deleted.
A discovery that fails warns, keeps the last list, and is tried again ten
minutes later, not on every refresh. A repo whose rulesets can't be read
is named on the warn line and left out (kept, if the last list had it);
the other repos are enrolled, and discovery runs again ten minutes later.

## What you see

- **The `releases` section** sits below the pull requests. One row per
  open PR into production, per repo (the 50 most recently updated; a repo
  with more says how many are not shown on the warn line), as `repo#N`: a chip for its review
  state (`needs approval` gold, `approved by <who>`, `approved by me`,
  `changes requested`, `DRAFT`), a kind chip (`release`, or gold
  `hotfix`), CI (read through the same Actions fallback as the pull
  requests section when the token cannot see the check rollup), author,
  age, title. `A`
  never hides a release: an approved one is in flight until it merges.
- **The `stage:` line** under each repo counts what the staging branch
  carries ahead of production by tag: `stage: 3 units ahead of main · 1 go
  · 1 hold · 1 untagged`. A unit is a first-parent commit of staging that
  is not on production; its PR number is read from the commit subject
  (`Merge pull request #N` or a squash's `(#N)`), and the tags
  `go_tag_prefix<N>` / `hold_tag_prefix<N>` decide the count. Untagged
  counts as hold: a unit nobody tagged does not release. Where an
  automation tags the units once their staging deploy succeeds and re-cuts
  an unapproved release PR (the promote workflow's default), an approved
  release keeps its cut, since a re-cut would dismiss the approval: its row
  then ends with `2 go units waiting`, the go units on staging newer than
  its head, which join the next cut. `o` and `y` give
  its compare page.
- **Since the cut.** While a release is open and the
  [`promote`](promote.md) workflow names the first tier, the line ends
  with what happened below production after the release was cut: `since
  the cut: +3 dev, +1 stage · dev ≠ stage`. The counts are the PRs merged
  into each branch after the cut, however they were merged. The cut is
  the moment the release's head commit landed on staging (the merge time
  of the staging PR behind it), so the last unit in the release is not
  counted and a re-cut moves the moment with it. `dev == stage` means the
  two branches hold the same content, compared by their root trees, so a
  squashed promotion still reads equal. `enter` on the line gives the
  verdict and names up to eight PRs per branch. A change that landed
  after a release manager swept the tiers shows here without anyone
  asking. A back-merge counts like any other PR. A hotfix alone starts no
  count, and neither does a repo outside `[workflows.promote] repos`. A
  read that fails leaves the tail off and warns; it never shows an old
  count.
- **Who is running the release.** With `lease_label` set, an open issue
  carrying that label (in the manifest repo, else the first review repo)
  can say who is cutting which repo's release. Its body holds a block:

  ```text
  <!-- release-lease:begin
  {"leases": [{"repo": "web-portal", "holder": "carol",
               "since": "2026-10-28T03:18:00Z", "until": "2026-10-28T15:18:00Z"}]}
  release-lease:end -->
  ```

  The `stage:` line then starts its tail with `lease: carol 42m`, and
  `P` asks first before merging into that repo's staging branch as anyone
  else. With a lease and no release open yet, the counts read `since the
  lease` and start when it began. An entry past its `until` is over, and
  one with no `until` stands for a day. The holder is one short word (a
  login or a session name). An entry with a bad stamp, repo or holder is
  skipped with a warning and the others still count; of two entries for
  one repo the later one stands; the last block in the body is the one
  read. dillodash only reads the issue: whatever takes the lease writes
  it, and nothing is blocked by it.
- **A PR into production that is not a release** (its branch has neither
  prefix) is listed last in its repo, dimmed, with the chip `not a
  release`. It is not counted, and `A`, `M` and `D` refuse it. The
  release job's gates (`required_line`, `blocked_line`, a conflict) are
  not read for it: it never reads `blocked` and is never a failure in the
  summary. Set `list_other_prs = false` to hide them.
- **A queued release** shows under its night in the window section, not
  among the releases; its manifest item id is `rel:<repo>#<N>`. With
  `approval_queues_for_window = true` the approving review itself queues
  it (an open, non-draft `release/*` PR with an APPROVED review no older
  than three nights, a review with no recorded time counting as fresh; a
  hotfix never queues, and its `A` menu does not offer it), which is what
  the conductor's freeze picks up: it labels nothing before then. A
  release carrying the conductor's queued label is queued either way.
  Once the release is on its way (released NOW, or its slot came) it is
  back among the releases with its rail; one that ended without merging
  (a failure, a refusal) and still holds its approval goes back under its
  night, as the conductor would take it again.
- **A release in flight** (released NOW, or on tonight's manifest) shows
  its **rail** in the kind chip: a meter that fills as the release moves
  through the manifest repo's run, with the phase and its clock
  (`▰▰▰▰▱▱▱ deploying 3/9 · 2m`, `scheduled 16:00`, `rolled · re-cut`, `released`, `release
  FAILED`). See [Live progress](#live-progress).
- **A merged release** stays listed for `merged_keep_secs` (12 hours) and,
  when nothing is following it, shows its deploy in the second chip: `approve: prod` (an environment you
  review waits), `waits: prod` (someone else's), `deploying`, `deployed`,
  `deploy failed`, `deploy canceled`, `stuck? 1h05m` (a run queued or
  running longer than `deploy_stuck_secs`, 45 minutes by default),
  `no runner · 30m` (a job queued longer than `no_runner_after_secs`,
  10 minutes by default, that no runner has picked up), or `no
  Actions runs`. The card lists every run; a job no runner has picked up
  says the runner it asks for (`no runner has picked it up in 30m · wants
  self-hosted, acme-gpu (group gpu-pool)`). To tell, dillodash reads the
  jobs of a run that has not changed for `no_runner_after_secs`: one
  request per such run per read, free when nothing changed.
- **The summary row** counts `N releases need approval`, `N deploys wait
  on you (D)` and `N deploys stuck or failed`.

## `A` on a release

![A on a release: queue it for tonight's window, or release NOW with a reason](../shots/approve-menu.png)

![The release-now prompt: the reason, its length meter, and the exact comment that will be posted](../shots/release-now-prompt.png)

`A` works on the release's row or in its detail. It refuses drafts, your
own PRs, merged ones and a PR that is not a release, then offers:

- **queue it for the window (approve review)**, when
  `approval_queues_for_window = true` and the window workflow is enabled:
  posts the approving review and nothing else; the conductor queues it.
- **release NOW** (`release_now_command`, default `/release-now`): asks for
  a reason of at least `release_now_min_reason` characters with no double
  quotes, shows the exact comment, then posts the review **first** and
  `/release-now "<reason>"` second. If the comment fails after the review
  landed, the status line says the release is approved but the command
  was not posted. With the window workflow on and `release_now_dispatch`
  (default true), it then fires a `repository_dispatch` on the window's
  `manifest_repo`, event `release_now_dispatch_event` (default
  `release-now`), payload `{repo, pr, comment_id}`: the comment lives in
  the release repo, whose events never reach the manifest repo's
  workflows, so this is how the conductor there learns to merge now.
  With `release_now_dispatch = "comment"` the release repo's own
  workflow (one triggered by `issue_comment`) fires that dispatch, so `A`
  posts the comment only; the row is on its way from the post, exactly as
  after a dispatch. The
  payload only points at the comment; the receiver re-reads it by id. If
  the dispatch fails after the comment landed, the status line says the
  manifest repo was not told and points at `M`, and the row says **`✗ not
  told · M`** in bold gold: no spinner and no running clock, because
  nothing will pick it up. It stays followed, so `A` firing the dispatch
  again or `M` merging it by hand moves it on (once merged by hand it says
  `merged by hand` until the app repo's deploy runs are read).
- A **hotfix** lists NOW first (enter picks it): a hotfix into production
  is an emergency by definition.
- A release **you already approved for this head** is queued already
  (where approvals queue), so `A` offers only **release NOW**: the same
  reason prompt and exact comment, then `/release-now "<reason>"` and the
  dispatch, with **no second review** (yours stands). This is the path for
  an approved release the window bumped or rolled. Once the release is on
  its way, `A` says so and posts nothing.
- **Request changes**, always the last entry: a request-changes review
  with a reason of at least ten characters. The conductor's freeze skips a
  release that is not approved, so this is how a release comes out of
  tonight's window before the freeze, with no comment on the manifest.
- **Dismiss my approval**, after NOW on a release you approved: dismisses
  your approving review (by its id, read from the row or the PR) with a
  message. Withdrawn, the release leaves the queue; `A` approves it again,
  and so queues it again, whenever it should go (after a `/window-cancel`,
  say).
- **A command nobody picked up.** A `/release-now` posted from the PR page
  fires no dispatch, and a dispatch can fail. When the command has waited
  two minutes with no run (at once when this session's dispatch failed),
  `A` on the release offers one thing: fire the `release-now` dispatch for
  **that** comment (its id is the payload), with no second comment and no
  review. `M` stays the last resort after five minutes. Only a command
  by an approver of the release (an approving review), by you, or by a
  `[bots]` login counts, here and as the release being on its way; the
  dispatch's confirm names who posted it. In comment mode
  the release repo's workflow is expected to fire it, so `A` offers the
  dispatch only after five minutes with no run, as a fallback that fires
  it once (the receiver ignores a comment it already dispatched); `M`
  opens at the same five minutes. With `release_now_dispatch = false`
  nobody tells the manifest repo: no dispatch is offered, and `M` is the
  way at once.
- **From anywhere.** The same menu comes up whether the release was
  opened from its row under `releases`, from its row under a night
  (scheduled, bumped or rolled), from `:` (`repo#N` reaches the enrolled
  release repos too, not only the review repos), or from a link in the
  manifest. When no row carries the release (the state has not loaded,
  or a rate-limited refresh stopped early), `A` tells a release by its
  repo and branches: open into `production_branch` of an enrolled repo
  from a `release_prefix` or `hotfix_prefix` head. Until the enrolled
  repos are known (discovery has not run yet), `A` says `couldn't read
  release state … press r and retry` and posts nothing: a release never
  gets a plain review, and never the core's "a second review changes
  nothing". A release whose thread quotes a plan digest is still a
  release, not a plan.
- **Bumped.** A release the freeze left out of tonight (the manifest
  item's `bumped` flag) ends its rail as `bumped`; a bumped or rolled
  release you approved says `bumped — A: release NOW` on its chip, and
  its card's `A:` line says the same.

Without the window workflow, an approving review is just an approval, and
`M` merges whenever GitHub allows.

## `M` and `D`

- `M` on an approved release merges it with `merge_method` (a merge commit
  by default), naming the head so a branch that moved after the approval
  is refused by GitHub. It refuses an unapproved, draft, blocked or already
  merged PR. With the window workflow on, inside `release_from`–`end` it
  asks once ("This DEPLOYS production"). Outside the window, while
  `release_now_dispatch` can tell the manifest repo, `M` refuses and points
  at `A`: release NOW posts the command and fires the dispatch, and the
  release job merges. Merging by hand is the last resort, for when the
  dispatch can't fire (it failed this session, the command has waited
  five minutes with no run, which in comment mode means the release
  repo's workflow did not fire it, or `release_now_dispatch` is false); then `M` first asks you to call it an emergency (the
  `/release-now` reason belongs on the PR).
- `D` on a merged release (its row, or its detail) approves the environment
  deployments waiting on its merge commit, and nothing else: only runs
  whose head is that merge, only environments you are a reviewer of. With
  nothing to approve it says what the deploy is doing instead. The
  approval carries `deploy_approval_comment`.
- **An environment that automation approves is left to it.** When one of
  an environment's required reviewers is a `[bots]` login (a release job
  that approves its own merge's deploy, say), the row reads `waits: prod
  · automatic`, it is not put to you or counted as yours, and `D` leaves
  the key bar. If it still waits after `deploy_auto_grace_secs` (5
  minutes by default; 0 leaves nothing to automation) it becomes
  `approve: prod` and is announced like any other. `D` works throughout:
  with nothing else to approve, its question says who is expected to
  approve; with another environment that is yours, it approves that one
  and names the one it left. An environment reviewed only by people or
  teams is yours at once. This is about a merged PR's own deploy; a run
  in the `deploys waiting` section is one somebody started, and is never
  left to automation.
- `X` on a release (its row, or its detail) lists its runs: the release
  run in the manifest repo, then the runs on its merge (or head) commit.
  Pick one to re-run its failed jobs or every job, cancel it, reject the
  deployment it waits on (a second choice with its own prompt and confirm;
  `D` only ever approves). `x` reads a job's log in `$PAGER`. Every write
  asks first.
- While a deploy waits or runs dillodash follows it every
  `deploy_refresh_secs` (a light poll of its runs, not a whole refresh;
  the list refreshes when its phase changes) and says once per
  environment when one starts waiting for you (`web-portal#143: prod now waits for your approval —
  press D on its row`). With two gated environments in a row, approve the
  first, wait for the message, and press `D` again for the next.

## A manual release night

Everything an approver does on a night of manual releases happens in
dillodash, with no GitHub page and no CLI. With `set_approve` and
`server_lane` (below), it is one `A`, one reason and then watching.
`gh dillodash --demo-night` replays one offline; these shots are its
steps.

![A release night after the freeze: the approved release the window bumped says A: release NOW, the migration holds its slot nine minutes into the window](../shots/night-1-bumped.png)

- **`A` on a release row** in the list is the detail's `A`: no need to
  open it first. A release the freeze bumped keeps its approval, so `A`
  offers NOW, not a second review.

![A on the bumped release: both releases are ready and approved, so the whole set leads, released NOW in lane order with one reason](../shots/night-2-set.png)

- **The whole set leads.** When two or more releases are ready, `A` on
  any of them offers `release the whole set NOW (N), in lane order`
  first. One reason covers them all, and the confirm lists each release
  with its head, the approvals that already stand and the releases left
  out (and why).

![One reason, one confirm: the command goes on each release in lane order, and the list says whose approval already stands](../shots/night-3-confirm.png)

- **Identity before posting.** With `[github] approvers_team =
  "org/team"`, dillodash checks that the login it posts as is an active
  member before it posts anything a bot accepts only from an approver: the
  approving review that queues a release, `/release-now`, the window's
  `/attend`, `/release` and `/window-cancel`, and `/approve`. A bot login
  is always refused, team or not. The refusal names the login, and when
  the token came from `GH_TOKEN` or `GITHUB_TOKEN`, the variable to unset
  (a token exported for something else in that shell is the usual way to
  post as the wrong account). When the token cannot read the team (a
  fine-grained token without the organization's Members read), dillodash
  warns and posts; `config check` says which.
- **A slot on the manifest.** When a release that was sent NOW still holds
  a slot on tonight's manifest (the scheduler's `scheduled` flag, not yet
  run), the same flow asks whether to post `/window-cancel rel:<repo>#<n>`
  there, so the window does not reach a release that is merged already.
  For a set it is one question for every slot; if one of its cancels
  fails, the status line names the ones posted before it and the ones
  not tried. The item id comes from the manifest only when it is a
  well-formed `rel:` id of that release; otherwise it is built from the
  PR. On an event-driven lane
  the item holds a place in the lane, not a slot, and the question says
  so with its estimate (`a place in the lane (est. 23:12)`).

![Posted: the portal is on its way, the migration is queued in the release lane behind it, and its manifest slot is canceled in the same flow](../shots/night-4-lane.png)

- **The lane runs it.** The manifest repo releases the set one at a
  time, in lane order: the next release reads `queued in lane` until its
  turn, and nothing is yours until a deploy waits on you. A release ahead
  that does not verify holds the rest (`held · A`, on your turn).
- **Environments.** A release whose deploy waits on an environment ends
  as `deploy waiting · D`, and its message names the environment. `D` on
  its row approves it; a second one is offered the same way. One that
  automation approves reads `automatic` and asks nothing of you.
- **The countdown.** A release in flight counts down on its row
  (`deploying · 23m left`, then `over by 4m`) from its manifest item's
  estimate (`T_s`), or from `apply_budget_mins` when it has none. A
  release queued in the lane has not started, so it has no countdown;
  its countdown and its timeout count from when the lane takes it.

![Watching: the portal released, the lane ran the migration, which waits on prod, the one environment people approve: D](../shots/night-5-prod.png)

![prod approved: both releases out, with one A, one reason and one D](../shots/night-6-done.png)

- **Without `server_lane`** the set's NOW is not offered (the commands
  would all start at once), and a night is one `A` per release.
  `lane_order` then lists the release repos in the order they go out:
  when a release lands, its message names the next approved release in
  the lane (`next in lane: <repo>#<n> — A on its row: release NOW`), and
  NOW on a release while another in the lane is still on its way asks
  first. A release whose manifest item carries its own `lane` and
  `lane_order` follows the manifest instead of the config.

## The whole release in one approval

With `set_approve = true`, `A` on a release can offer the whole release
when two or more releases are ready. (Marks, `m` then `A` on PRs, are
another thing and need no setting: see [the list](../display.md).) Each entry has its own condition,
and with neither met `set_approve` changes nothing:

- **`approve the whole release (N): queue every one for <night> window`:**
  one confirm, then one approving review per release, each pinned to the
  head on screen. Offered when approvals queue releases
  (`approval_queues_for_window` with the window workflow on) and at least
  one release still needs your review.
- **`release the whole set NOW (N), in lane order — one reason for all`:**
  the same reviews, then one reason, then the command on every release
  and its dispatch, in `lane_order`. Offered only with `server_lane`
  (below): without a lane on the manifest repo the commands would all
  start at once.

The single release's own choices stay below them. The confirm lists
every release in lane order with its head, marks the ones your approval
already covers (no second review is posted), and names each release
left out and why: a draft, your own, changes requested, failing checks,
or a repo outside `allowed_repos` (read-only here). A hotfix is never
part of the set.

Every review and every command is your own, on its own PR, exactly what
`A` on each row would post. The set saves keystrokes; it is not a new
kind of approval. Reviews go first, all of them:

- **A review that fails** (or a head that moved while the confirm was
  up): NOW posts no command at all, so the lane never runs a set with a
  hole in it. The status line names what failed; `A` again approves the
  rest.
- **A command that fails:** the ones after it in lane order stay
  unposted, and the status line names them.
- **Slots on tonight's manifest:** one question afterwards offers their
  `/window-cancel`s together.

### The release lane (`server_lane`)

With `server_lane = true` the manifest repo keeps the lane order itself:
it takes each posted command, releases them one at a time in lane order,
and stops the rest when one does not verify. dillodash then:

- **never asks first** on NOW while another release is on its way, and
  names no next release in the lane;
- **names the set in every dispatch** (`set` in the payload: each member
  as `repo#n`, in lane order), so the lane can wait for an earlier member
  whose dispatch arrives late;
- **reads the lane's labels** (`lane_queued_label`, default
  `release:now-queued`; `lane_held_label`, default `release:held`):
  - a release waiting its turn reads `queued in lane`, and the lane's
    turn, not yours;
  - one held because a release ahead of it did not verify reads
    `held · A` and is on your turn: `A` posts the command again. Its
    approval stands, so no second review is posted.
- **reads the lane's comments** on the release (from a `[bots]` login or
  the window's `conductor_bot`), the newest since the command:
  - `**Held:** <cause>, so this release did not start (…)`: the held
    row's card shows the lane's own cause (its first clause, such as
    `rel:web#40 ahead of it in the release lane ended deploy_failed`);
  - `**Held:** the release lane crashed (…) before it reached this
    release`, when the lane says a re-run resumes it with no new
    command: `held · lane crashed`, the lane's turn, not yours, and
    nothing urges a second command;
  - `**Resumed:** …` after a crash clears the hold: the release reads
    `queued in lane` again, even before the label follows;
  - ``**Waiting:** <release> … is `deploy_pending` …``: `queued in lane`,
    `waiting behind <release> (deploy pending)`, until that release has
    its verdict.

Leave `server_lane` off unless the manifest repo runs such a lane:
without it the set's NOW is not offered, and a NOW on one release asks
first while another in the lane is on its way.

## Blocked and refused

A release job can refuse a command: a gate the release does not pass, a
review that does not stand. dillodash shows why and what moves it on:

- **A refusal** (the release job's `**/release-now refused:** <reason>`
  comment) reads `release refused` on the row, and its turn and hint
  carry the reason's first sentence (`release refused: … is BLOCKED by
  gate 2 …`) with the next step: fix what it names, then `A` posts the
  command again. The card's outcome line has the whole reason. The hint
  offers neither `x` nor `X`: a refusal is not a run.
- **Merged anyway.** A release merged after its refusal (by hand, so not
  by the release job) reads `merged, not released` and is a failed turn:
  nothing ran or verified it. Its card keeps the refusal's reason.
- **A body that already says so.** With `blocked_line` (a regular
  expression matched per line), a release whose body has a matching line,
  and no line matching `unblocked_line`, reads `blocked` on its row
  before anything is posted. Its turn shows the line and that a fix or
  an unblocking line clears it; `A`'s NOW confirm warns that the release
  job will refuse it; the whole-set NOW leaves it out, with the line as
  the reason. All three lines are regular expressions you write for
  your own tooling; dillodash matches no fixed text. For example, say
  the release tooling writes one verdict line per cut,
  `**Gate 2: pass**`, `**Gate 2: tracked**` or `**Gate 2: BLOCKED**`,
  and a waiver as `Waiver: acme/web-portal#124`:

  ```toml
  [workflows.release_pr]
  required_line = '^\*\*Gate [0-9.]+: '                                  # any verdict line
  blocked_line = '^\*\*Gate [0-9.]+: (BLOCKED|tracked)\*\*'              # both verdicts that need a waiver
  unblocked_line = '^Waiver: [A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[0-9]+[ \t]*$'   # only owner/repo#N counts
  required_line_repos = ["acme/web-portal", "acme/infra"]               # the repos the gate runs in
  ```

  `blocked_line` covers `tracked` as well as `BLOCKED`: both need a
  waiver before the release job takes the release.
  `unblocked_line` asks for the `owner/repo#N` shape, so a waiver line
  that names no issue clears nothing. When a body has several verdict
  lines (those matching `required_line`), the **last** one decides, as
  the release job reads it: a `BLOCKED` followed by a `pass` is not
  blocked. Without `required_line`, the last `blocked_line` match is the
  one shown.

  All four are off by default. dillodash never edits a release's body:
  the line that unblocks it is the author's or the tooling's to add.
- **No gate line at all.** With `required_line` set, a release whose body
  has no matching line reads blocked the same way, with the reason `no
  gate line`: the row's chip, the turn, the NOW warning and the
  whole-set NOW all say so. An `unblocked_line` does not clear it: the
  release tooling has to write the gate line, so a re-cut does.
  `required_line` never applies to a hotfix (a head under
  `hotfix_prefix`), and with `required_line_repos` set only to releases
  in those repos (empty: every release repo), matching a release job
  that gates only some repos and only release cuts.

- **A conflict with the production branch.** A release GitHub reports
  as conflicting with its base reads `blocked: conflicts with main`
  before NOW and is left out of the whole-set NOW: the release job, and
  GitHub's merge, refuse it until it is re-cut. GitHub's `UNKNOWN`
  (still computing) is not a conflict.

## Live progress

![A release in flight on the list: its rail is a pip per phase, filled as it goes, with the phase and its clock](../shots/release-rail.png)

![Mission control for a release in flight: the T+ clock, a rail of one segment per phase, one row per phase with its clock and its technical tail, the run](../shots/release-card.png)

![The rocket bursts: rainbow ripples roll out through the tunnel and the first spiral galaxy wheels open](../shots/release-launch-burst.png)

![When a release lands: a kaleidoscope tunnel, spiral-galaxy fireworks, Amos tumbling through every hue and RELEASED! swinging in rainbow block letters](../shots/release-launch.png)

From the moment a release is sent on its way, dillodash follows it to its
outcome and shows where it stands, in near real time, without waiting for
the next refresh.

**What it watches.** The conductor's release job runs in the window's
`manifest_repo` as one run of `apply_workflow` (default `apply.yml`), fired
by a `repository_dispatch`; its title names the release
(`apply_run_match`, default `rel:{repo}#{number}`). The run's steps say the
phase: *setup*, *validating*, *merging*, *approving envs*, *deploying*,
*verifying* (the alarms are read after a settle: the manifest item's
`settle_s`, five minutes when it has none), *finishing*. On the
release PR the job leaves an outcome comment and the conductor's labels
(`applied_label`, `failed_label`, `pending_label`, `reverted_label`).
dillodash reads these
headings, each followed by ` (<how>)`: `## Released`, `## Release NOT
RUN`, `## Release FAILED: merge refused`, `## Release merged; the deploy
is WAITING on an environment approval`, `## Release merged; the deploy is
WAITING: no deploy run has started yet`, `## Release merged; the deploy is
WAITING: the deploy run is still running`, `## Release FAILED: the deploy
did not succeed`, `## Release UNVERIFIABLE`, `## Release FAILED
VERIFICATION, NOT reverted`, and `## Release FAILED VERIFICATION and was
REVERTED at the runtime`. Any other heading is not an outcome.

The three WAITING headings are not an ending, though the job's run ends
green on them: the release reads `deploy waiting · D` (an environment
approval), `deploy waiting: no deploy run yet`, or `deploy still running`,
and its comments keep being read, whatever its labels and however long
ago it merged, until a later outcome comment (the settle job's `##
Released`, `## Release FAILED: the deploy did not succeed`, `## Release
UNVERIFIABLE` or `## Release FAILED VERIFICATION, NOT reverted`) settles
it. A release REVERTED at the runtime reads `reverted`, a failure, and
its next step: an approver merges a revert PR into the production branch;
until then a push to it redeploys the release. `reverted_label` in
`[workflows.maintenance_window]` (default `window:reverted`) names the label the
conductor puts on such a release, read like `applied_label`. The
job may also say `## Deployed — verifying` the moment the deploy
succeeds, before the settle: not an outcome, but the time the settle
meter counts from, and, with the run out of sight, the release reads
*verifying* from it. It is believed on the same terms as an outcome (a
bot, and a link to a run of the `manifest_repo`). An
outcome comment is believed only when it is the job's own: posted by a bot
(a `[bots]` login, or the window's `conductor_bot`) **and** carrying a
`Run:` line that names an Actions run of the `manifest_repo`
(`https://<host>/<owner>/<repo>/actions/runs/<id>`). Anyone can type
`## Released`; a heading from a person, or with no such `Run:` line, is
shown in the card as not believed and never turns a release green. A
release that ends by a label alone, with no run seen, draws the outcome
and says so, not every phase as passed. On a window night the
manifest item's status says *scheduled*, *waiting for slot* (terraform
items first, or `/release`), *dispatched*. On an event-driven lane an
item's `start_utc` is an estimate (`start_is_estimate`): it starts as
soon as the item ahead in its lane is final, so the chip reads `scheduled
est. 23:20`, `waiting in lane` while the conductor's status is `waiting
for rel:<repo>#<n>`, and never `slot passed` while the item ahead still
runs; its clock starts at the manifest's `dispatched_utc`. The app repo's own deploy runs
on the merge give the `n/m` while deploying. The newest signal wins, so a
`/release-now` posted again after a failed run reopens the story with the
new run.

**What you see.**

- **The row's rail**: one pip per run phase, filled blue for a phase
  done, gold for the one running (it breathes while the phase runs, and a
  sweep of light crosses the rail when the phase changes), a thin line for
  the phases to come, a solid gold block where a release failed, every pip
  filled once released. Next to it the phase and its clock, and a spinner
  (a rolling ball while a dispatch waits for its run). A scheduled release
  shows its slot and no spinner. The chip says how it ended: `✓ released`
  pale blue, `✗ release FAILED` dark gold, `deploy waiting · D` and
  `bumped — A: release NOW` bold gold (yours to act on).
- **The detail's mission control**, in the release card: the state chip,
  the run and attempt (or the night and slot), a bold `T+` clock since the
  command (`T-` to the slot) with the apply budget's countdown after it,
  the rail across the card as a stepper (one segment per phase, filling
  within the running one: deploying by runs done, verifying by the
  settle), Amos walking above it on a screen of 32 rows or more (the
  splash's Amos, small, in his own colors), one row per phase with its
  glyph and clock and a technical tail (the merge sha, `n/m runs`, the
  settle countdown, the approver; the running step bold), the outcome and
  the merge once it ends, the run's URL, and the last poll error if there
  was one. The card's rule line comes after the steps while a release is in
  flight, so every step fits at 24 rows. It redraws every frame while
  live.
- **One message when it ends**: `web-portal#90 released — verified on
  9f8e7d6 after 6m02s`, with the launch; `release FAILED at verifying —
  <detail>; run: <url>`; `release refused — <reason>`; a notice for
  *rolled*, *not run*, *canceled* and *lost track*.
- **A deploy held at an environment.** When the merge is done but the
  deploy run waits on a required-reviewer environment (the `WAITING`
  heading, or `pending_label`), the release ends as **`deploy waiting ·
  D`** in bold gold: the rail stops at *deploying*, the card
  says `D` approves the waiting environment (if you review it, and unless
  automation is still expected to) and that
  `window:pending` is swapped for `window:applied` by hand, and one notice
  names the environment. Once someone swaps the label, the row follows it:
  `released` for `applied_label`, `release FAILED` for `failed_label`.

**How often.** Every `progress_poll_secs` (30 s) while something is in
flight: one listing of the apply runs when a release has no run yet, the
jobs of each run in progress, the comments of each release waiting for its
outcome, and nothing at all when nothing is in flight (a scheduled release
is polled from ten minutes before its slot, or from ninety minutes before
an estimated start). The whole-dashboard refresh is
untouched. A release with no outcome after `progress_timeout_secs` (90
minutes) is marked *lost track* and left alone. With `progress_poll_secs =
0` nothing is followed and the chips read as before.

**Without the manifest repo.** A token that cannot read the manifest
repo's Actions turns that half off for the session, with one notice; the
PR's labels, comments and deploy runs still carry the release to its
outcome. Set `apply_workflow = ""` to skip the runs on purpose.

**ASCII and motion off.** The rail draws with `#` and `-`, Amos in line
art; with `motion = "off"` nothing breathes or
sweeps and the card still redraws on every poll.

## Permissions

On every release repo the token needs Pull requests read and write (the
review), Issues read and write (the `/release-now` comment), Contents read,
Actions read, Metadata read (discovery), and for `M` and `D` Contents and
Deployments read and write; for `X`, Actions read and write. The release-now dispatch needs Contents read
and write on the window's `manifest_repo` (a `repository_dispatch` is a
contents write there); following the release there needs Actions read on
it (the run's jobs and steps). With `[github] approvers_team`, organization
Members read lets dillodash check the posting login is in the team before
`/release-now` goes out; without it dillodash warns and posts unchecked
(the bot still refuses a non-member). In comment mode dillodash fires the
dispatch only as the fallback, so the manifest repo's Contents write is
needed only for that; `config check` then looks in each release repo for
a workflow on `issue_comment` that mentions the command, and reports
(never fails) what it finds. A repo the token cannot see shrinks the
section and puts the reason on the warn line; a repo whose read fails keeps
its last good rows with a warning.

GitHub can answer a read in part: when one field of a pull request fails,
it returns that whole PR as null and names the field in its errors. A
release is never dropped for that. The read lists the PRs by number beside
the full read, and reads a nulled one again by its plain fields (title,
branch, head, body, labels). It then lists with the kind chip
`read in part` and no checks, reviews or merge state, and "your turn"
asks you to check it on GitHub (`o`); a whole-set approve leaves it out.
The warn line names it, `web-portal: GitHub read #91 in part (<error>)`,
and names any PR GitHub would not answer for even then
(`GitHub would not read #92 into main (<error>): not listed`). An error
under one check the token cannot read nulls only that check, and says
nothing.
