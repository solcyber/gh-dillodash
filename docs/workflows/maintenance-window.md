# The `maintenance_window` workflow

For organizations that apply disruptive changes in a nightly window run by
a **conductor** bot: an approved disruptive change is labeled and queued,
a manifest issue per night lists the slots, and people check in with
commands on that issue. dillodash shows the queue by night and posts the
commands.

```toml
[workflows.maintenance_window]
enabled = true
manifest_repo = "acme/infra"      # where the manifest issues live
timezone = "UTC"
cutoff = "12:00"                  # last moment to /attend; the freeze
start = "16:00"                   # the window opens
release_from = "15:55"            # /release counts from here
end = "17:00"
```

The times are the shipped example, not a recommendation: set your
conductor's. Every label, command and time has a key in
`config.example.toml`. Every time on screen is formatted in the
configured zone with its abbreviation (`16:00 UTC`); `tz_label`
replaces the abbreviation (`tz_label = "ET"`; default `""`, the zone's
own, such as EST/EDT). The examples below assume the example window.

## What you see

![A PR queued for the maintenance window, opened: its plan card, disruptive and revertible](../shots/window-card.png)

- **The section** `queued for the maintenance window` sits below the pull
  requests. It is grouped by the night each item will run in, the next
  window first. A terraform row shows the status (`queued`, `scheduled
  16:04 UTC` once the freeze has slotted it, or `rolled: <reason>`), the
  stack, and `revertible` or **`attended night needed`** for an item that
  runs only when someone posts `/attend` and `/release` on that night's
  manifest. A release row (with `release_pr` and
  `approval_queues_for_window`) keeps the release workflow's chips:
  `scheduled 16:04` (no zone) once slotted, `waiting for slot`, then its
  rail once it runs. A release whose head moved after the freeze (a
  re-cut) reads `rolled · re-cut`: the freeze froze the old head
  (the item's `head_sha`), so the slot will not run it, and a fresh
  approval joins a later night; release NOW is the way to ship it
  tonight.
- **The night's manifest issue is the first row under its sub-header**
  (chip `manifest <phase>`), never a loose row in `issues`. `enter` opens
  it, `o` opens it in the browser, `W` acts on its night. In its title's
  place (the title repeats the night above it) it draws the night's
  timeline: the window from its start to its end, a mark per slot in run
  order (a blue dot scheduled, gold running, a blue block done, a gold
  block failed) and a gold bar for now while the window is open. With no
  slot yet and the window not open, it says what the row is for.
- **The sub-header** names the manifest, counts down to the start
  (`starts in 2h03m`: blue, gold in the last quarter hour, `live now` once
  the window opens; a narrow screen clips the attendance before it), and
  shows who attends and who checked in. When a
  held item needs someone, it says so in gold: `needs /attend (W) by
  12:00 UTC` before the cutoff, `nobody attending: not-revertible items
  roll` after it, `/release now (W) by 16:10 UTC` from `release_from`.
  With `closer` set, a night past its `end` that is not closed yet says
  `closes at <closer>`, then `closer late`.
- **Attended nights.** With `attended_days` set (`["tue", "thu"]`), only
  those nights ask for `/attend`. Another night says `not an attended
  night (W attends tonight anyway)` in the plain header color, and past
  the cutoff `held items roll to Thu`.
  This is a team's convention, not a rule the conductor checks: `W`
  posts the commands on any night, and they count. Unset, every night
  asks, as before.
- **A missed freeze.** When the freeze never ran, the conductor fires
  nothing that night. dillodash shows a gold `missed freeze` chip and the
  recovery (`missed_freeze_hint`) on the night, and `W` stops offering
  `/attend` and `/release` there. It tells by the conductor's comment
  carrying `missed_freeze_marker` (`MISSED FREEZE`), or by the manifest
  still `open` `missed_freeze_grace_mins` (30) after the cutoff. A
  `/window-cancel` is still offered.
- **A queue entry a later push killed goes back to the pull requests section.**
  The queued label stays on a PR until the freeze re-validates it, so
  dillodash compares the queue notice's plan id with the PR's plans: still
  one of them, the row stays; dead with no `/approve` on the new plan, the
  PR moves back as gold `re-planned since queued` and counts in "on you";
  dead but a newer plan is approved or applied, it moves back with its
  ordinary chip.
- **The summary row** counts `N queued tonight`, and leaves the count out
  when nothing is (a release already in the lane, or on its way, has left
  the night's list).

## `W`

From the list (on a queued terraform row, a release row under a night, or a
manifest row), from a queued PR's or release's detail, or from the
manifest's own detail, `W` opens a menu for that night, or the next night
with a manifest: `/attend`, `/release`, `/window-cancel <id>` (only for the
selected item: `#N` for a terraform PR, `rel:<repo>#<N>` for a release,
as the manifest writes it when that is a well-formed `rel:` id of the
release, else built from the PR),
open the manifest issue. Each entry says why it would or would not count
now, using the conductor's own rules: `/attend` only before the cutoff;
`/release` only from an attendee, from `release_from` to `end` (with
`late_skip` set, it says nothing new starts after it); neither on a
missed freeze; a cancel
only before the item starts or while it waits for `/release`. A release
joins the manifest only at the freeze, and the conductor refuses a cancel
for a `rel:` id the manifest does not list, so before the cutoff the
release's cancel entry is marked `(not now)` and says what takes it out
instead: a Request changes review on the release PR. A command the
conductor would refuse posts nothing and says why. Anything else asks y/N,
checks the rules again after the answer (a confirm left open past the
cutoff posts nothing), then posts the plain command as a comment on the
manifest. dillodash
refreshes 45 seconds after posting and reads the conductor's reply.

The conductor decides who may run window commands. When `team` is set,
the menu title names it (`commands count only from @org/team`). With
`[github] approvers_team` set, dillodash also checks the posting login is
a member before it posts, and refuses otherwise, naming the login (see
[release-pr.md](release-pr.md#a-manual-release-night)); without it, a
command from someone outside the team is posted and the conductor's reply
refuses it. A bot login is never posted as.

Posting needs the token's Issues read and write, because the manifest is
an issue.

## Reserved stacks

Some conductors also refuse an *immediate* apply to the stacks the
window owns for a span around it, even a harmless one, unless the command
carries the outside-window flag. Tell dillodash the span and the stacks:

```toml
reserved_from = "15:50"           # with reserved_to; a span past midnight wraps
reserved_to = "17:15"
reserved_stacks = ["prod/*"]      # path patterns; [] = every stack
```

Inside the span, `A` on a plan that is not disruptive but goes to a
reserved stack asks first: wait until `reserved_to` (the first entry), or
apply now with `outside_window_flag` and a reason, as for a disruptive
plan. Outside the span, or on another stack, nothing changes.

## The protocol the conductor must speak

**Labels** on a queued pull request: `queued_label` (default
`window:queued`) when queued; `scheduled_label` (`window:scheduled`) once
the freeze gave it a slot; `rolled_label` (`window:rolled`) when it rolled
to a later night; on a release the conductor ran, `applied_label`
(`window:applied`) when it verified, `failed_label` (`window:failed`)
when it did not, `pending_label` (`window:pending`) when it merged and
its deploy waits on an environment approval, and `reverted_label`
(`window:reverted`) when it failed verification and was reverted at
the runtime (the release workflow's live progress reads them).

**The queue notice**, a comment by `conductor_bot` on the PR when it is
queued:

```
<!-- window-queue {"night": "2026-10-22", "plan_id": "<64 hex>", "stacks": ["prod/07-warehouse"], "queued_at": "2026-10-21T18:02:00Z", "revertible": true} -->
```

**What the conductor says on the PR** after that, each read by the plan
card of the [`terraform_approve`](terraform-approve.md) workflow (from
`conductor_bot` or the digest bot), so the card follows the approve past
`/approve posted`. The queue notice names its plan in the marker; the
others name none and count for the newest `/approve` before them. A newer
`/approve` or apply outcome replaces any of them:

| Comment (first line) | The plan card reads |
|---|---|
| `**Queued for the maintenance window: the night of <date>, …**` | `queued for the window, night of <date>` (the marker's `plan_id` names the plan) |
| `**Scheduled** for the maintenance window tonight (…)` | `scheduled for tonight's window` |
| `**Not scheduled tonight (<night>): <flag>** — <reasons>.` | `not scheduled tonight: <flag> (<first reason>)` |
| `**Rolled:** <why>` | `rolled: <why, its first clause>` |
| `**Rolled:** at its slot the approval no longer validated — …` | the same, and the approve no longer stands: `A` approves again |
| `**Removed from the maintenance window** by @login` | `removed from the window by @login`, and the approve no longer stands |

**The manifest issue**, one per night in `manifest_repo`: labeled
`manifest_label` (`window-manifest`), titled by `manifest_title` with the
night's date (`Window {night}` by default), and opened by `conductor_bot`
or a `[bots]` login. A labeled issue titled otherwise, opened by anyone
else, or whose block names another night is not read as a manifest. `{hhmm}` in the title is the
window's start, and any `HH:MM` in it, literal or `{hhmm}`, matches any
time, so a manifest opened before the start time changed is still read.
It carries a machine block in its body:

```
<!-- window-manifest:begin
{"night": "2026-10-22", "phase": "open", "attendees": ["carol"],
 "items": [{"id": "#42", "repo": "infra", "pr": 42, "flag": "scheduled",
            "revertible": false, "start_utc": "2026-10-22T16:04:00Z",
            "release_by_utc": "2026-10-22T16:14:00Z", "head_sha": "<40 hex>",
            "status": "waiting for /release until 2026-10-22T16:14:00Z", "reasons": []}]}
window-manifest:end -->
```

Phases are `open`, `frozen`, `running`, `ran`, `skipped`, `closed`. Item
ids are `#N` for a PR in the manifest repo and `rel:<repo>#<N>` for a
release from another repo. `head_sha`, when present, is the head the
freeze froze.

An item may also carry the freeze's estimate, every field optional (an
older manifest has none, and a value that is not a number reads as
unsaid): `T_s` (the whole item, in seconds), `A_s` (the apply), `R_s`
(the revert reserve), `settle_s` (the verify step's settle before the
alarms are read), `lane` and `lane_order` (its 1-based place among the
lane's scheduled items), and `samples` (where the apply estimate came
from). On an event-driven lane an item starts as soon as the one ahead of
it is final, so its `start_utc` is an estimate (`"start_is_estimate":
true`), its status reads `waiting for <id of the item ahead>` while it
waits, and `dispatched_utc` records when it was sent. dillodash then shows
`scheduled est. 16:04`, moves the item's mark on the night's timeline to
its dispatch, and treats only a dispatched item as started: `W`'s
`/window-cancel` is offered for an item that waits, whatever the clock
says, as the conductor itself decides. When two manifests exist for a night, the lowest issue
number wins. A conductor comment carrying `missed_freeze_marker` marks a
night the freeze never ran.

**Commands** dillodash posts on the manifest: `/attend`, `/release`,
`/window-cancel #N` or `/window-cancel rel:<repo>#<N>`. Name them as your
conductor does:

```toml
attend_command = "/attend"          # default; marks the poster attending the night
release_command = "/release"        # default; an attendee checks in to release the held items
cancel_command = "/window-cancel"   # default; takes an item out of the window (its id follows)
```

**Replies** dillodash recognizes, by their first line:

| Reply | Meaning |
|---|---|
| `@login is attending the night of …` | attending |
| `` `/attend` from @login is after the cutoff `` | too late |
| `@login: only members of @org/team can run window commands` | not a team member |
| `` @login: `/release` counts only from someone who posted `` | not an attendee |
| `Checked in: @login.` | checked in |
| `` `/release` counts from … `` | too early |
