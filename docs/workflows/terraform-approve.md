# The `terraform_approve` workflow

For repositories where applying infrastructure is gated on a comment: CI
plans every stack a pull request touches, posts a **plan digest** with a
plan id, and an apply pipeline runs only when an approver posts
`/approve <plan-id>`. dillodash's `A` key automates the approver's side,
and the detail view shows every plan's state.

Turn it on with:

```toml
[workflows.terraform_approve]
enabled = true
```

Every name below has a key in `config.example.toml`: the bot login, the
plan workflow's filename, the gate status context, the command and its
flags, the minimum reason length, the ceremony window.

## What `A` does

![A terraform PR's detail with its plan cards: the plan id, what changes, the destroy count and the window verdict](../shots/terraform-approve.png)

![A on a terraform PR: which plan to approve, with its destroys](../shots/terraform-approve-menu.png)

1. Scans the PR's comment thread for plan digests and keeps only the
   **live** ones. Several live stacks: a menu asks which; a plan-set is
   offered as one entry.
2. Shows the **exact comment** it will post, flags included, and asks. If
   the plan destroys anything you must type the destroy count: the same
   intent check the validator enforces.
3. If the digest's verdict says the plan is **disruptive** and the
   `maintenance_window` workflow is enabled, a plain `/approve` queues it
   for the next window instead of applying it. `A` says so and offers the
   deliberate alternative, `--outside-window="<reason>"`, with a reason of
   at least `outside_window_min_reason` characters and no double quotes.
   The prompt counts down and refuses enter until the reason is long
   enough. Advisory ("shadow") verdicts queue nothing and get no question.
   A plan that is **not** disruptive but goes to a stack the window
   reserves (`maintenance_window` `reserved_from`, `reserved_to` and
   `reserved_stacks`), while the reserved span is on, gets the same
   choice: the dispatcher refuses a plain `/approve` there until the span
   ends, so `A` offers to wait (the first entry) or to apply now with the
   flag and a reason.
4. Posts the `/approve` comment, then a GitHub approving review (a ruleset
   usually requires one for the eventual merge), best effort. When your
   review already stands on the PR (a plan you queued that the window
   bumped, now approved with `--outside-window`), `A` still offers the
   command and skips the review.
5. With no live plan it falls back to a plain review approval after a
   confirmation that says what it found. An **applied** plan is not live:
   an applied PR that is still open is waiting for the review that lets it
   merge, so `A` submits only that review, or, when you already reviewed
   it, says so and posts nothing.

Drafts are refused, and so is approving your own PR.

## A set: `m` marks, `A` approves the marked PRs

What marks are and who can mark is in [the list](../display.md); this is
what a set does with a terraform PR in it.

`m` in the list marks the selected PR at its head, and only at a head
you opened: open it (enter), read it, come back, `m`. A PR pushed to or
retargeted since you opened it is refused until you open it again; `m`
on a marked PR unmarks it, or takes a moved mark again on the new head
you opened.
`Esc` twice with no filter clears every mark. With marks, `A` in the list
(its chip reads `approve N marked`) approves exactly the marked PRs,
wherever the cursor is, in one confirm. It reads each one again first,
then lists every member with its head and what posts on it, and every PR
left out with why. A set too tall for the screen is refused rather than
confirmed with members out of sight, and a confirm the window shrinks
under is withdrawn with nothing posted.

- **A terraform PR** gets what `A` would post on it if `A` asked nothing:
  the plain `/approve <plan-id>`, byte for byte, then the review. A
  disruptive plan queues for the window, and the line says for which
  night. A disruptive ceremony goes in only inside its own window.
- **Any other PR** gets a review, pinned to the marked head.
- **Left out**, to approve alone: a plan that destroys anything or whose
  count can't be read; several live plans; a disruptive ceremony outside
  its window; a reserved stack inside its span; a failed or stale last
  attempt; an `/approve` already posted; preflight not passed; a
  conflict; a PR that moved or was retargeted to another base since it
  was marked (`m` it again once you opened it); a PR that needs no review; a release (its own `A` approves its
  set); an open PR that left the list. A left-out PR keeps its mark,
  except one closed or merged since, or one your review already stands
  on with nothing to post: those are named and unmarked.

Posting goes member by member, after you answer: each member's head,
state and base are read again just before its post, and a head that
moved or a base that changed stops the set there (for an `/approve`, a
read that fails or brings no base refuses too; a review is pinned to its
head and goes on). The first failure stops the rest and names what was
and was not posted. Those still marked are tried again by the next `A`. A review that
fails after its `/approve` posted does not stop the set; `A` on that PR
then offers the review again, and the message, a stop's included, says
so. Nothing here writes `--outside-window` or
`--confirm-destroys`: those take a question, and a set asks one.

## Preflight and conflicts

Some validators refuse an `/approve` for reasons outside the plan. Two
keys teach `A` to say so instead of posting a command that will only be
refused. Both are off by default; `M` is unaffected.

```toml
[workflows.terraform_approve]
preflight_workflow = "preflight.yml"   # must pass on the PR's head first
refuse_conflicting = true              # a PR that conflicts with its base is refused
```

- **`preflight_workflow`** names the Actions workflow file whose run must
  succeed on the PR's head. A successful run on the head passes. If none
  has passed, the newest run decides: still queued or running reads
  `running`, otherwise `failed`. A canceled or skipped run gives way to
  an older run of the same workflow that finished. No such run reads
  `missing`. A row whose preflight is running or failed wears a
  `preflight running` or `preflight failed` chip beside its own chip
  (`awaiting review` stays, and so does whether it is on you). Each
  refresh reads the workflow's newest 100 runs once per repo, the repos
  side by side. A repo whose listed heads all passed is not read again
  (a pass is permanent), and a repo without the workflow is asked once
  per session. The repos the last refresh read are read again beside the
  list, so a steady refresh does not wait for the list before it sends
  them; a repo that gains its first unpassed head is read once the list
  is in. The plans card gives the verdict on the head. While preflight
  is not green, `A` explains (`preflight is still running on <sha> — the
  validator refuses /approve until it passes`, `preflight failed on
  <sha> — fix and push`) and posts nothing. When the verdict is not known
  to be green (the list's runs did not name the head, or it was running
  when the detail loaded), `A` reads the workflow's runs on the head
  before it decides. GitHub's head index can lag a run that has just
  finished, so when it has nothing `A` also reads the workflow's newest
  runs (two pages of 100) for the head. Only a run that is still going,
  one that failed, or no run after both reads makes it refuse. A read
  that fails posts nothing either.
- **`refuse_conflicting`**: when GitHub reports the PR as conflicting
  with its base (`mergeable` is `CONFLICTING`), `A` says `conflicts with
  <base> — rebase first; the validator refuses it` and posts nothing.
  GitHub's `UNKNOWN` (still computing) is not a conflict.

A PR with no live plan still gets the plain review `A` offers it: that
is not an `/approve`.

## The protocol the bot must speak

Comments are read from the bot login `digest_bot` (default
`github-actions`). Formats are exact; the regular expressions live in
`internal/workflow/terraformapprove`.

**A plan digest**, one comment per stack:

```
### plan `<env>/<stack>`

Plan-id: `<64 hex characters>`
Plan: 1 to add, 2 to change, 0 to destroy.
Window (policy; live): **non-disruptive**
https://github.com/<owner>/<repo>/actions/runs/<run id>
```

- The stack is `<env>/<stack>`, two path components.
- `Plan-id:` carries the sha256 the validator will check. `**Plan-id:**`
  (bold) is accepted too.
- The destroy count comes from the **last** `Plan: … N to destroy.` line
  in the comment. With none, `A` asks you to type it.
- The window verdict line is optional: `Window (<note>): **<verdict>**`
  where the verdict is `non-disruptive`, `disruptive · revertible` or
  `disruptive · NOT revertible`. A note containing `shadow` marks it
  advisory.
- An unbolded `Window (<note>): classification unavailable …` line means
  the plan bot could not classify the plan. The card shows
  `classification unavailable`. With the maintenance window workflow on,
  `A` reads it the dispatcher's fail-safe way, disruptive and not
  revertible: it asks queue or apply now (`--outside-window`), like any
  such plan. Without it, the confirm says the dispatcher classifies it
  again (fail-safe: an attended night) instead of "Applies at once". A
  plan-set with no disruptive member and an unclassified one reads
  unclassified.
- A repo that applies on approval, with no maintenance window, writes
  `Window: **n/a (apply on approval)**` (or `**n/a**`), or leaves the line
  out. Either way the plan is never disruptive: `A` posts a plain
  `/approve`, with no queue question and no `--outside-window` offer, even
  when the same config runs the window workflow for another repo.
- A link to the Actions run identifies which run posted it; a digest from
  an older run than the newest one for the head is stale.

**Notices** that supersede a digest for the same stack:

```
### plan `<env>/<stack>` — no changes
### plan `<env>/<stack>` — skipped by CI
### plan `<env>/<stack>` — not CI-planned
```

**A plan-set**, when a PR has more than one change-bearing stack. The
validator then accepts only the set id, and a per-stack plan id is refused:

```
### plan-set
…
<!-- plan-set: {"set_id": "<64 hex>", "head_sha": "<40 hex>", "members": [{"stack": "env/stack", "plan_id": "<64 hex>", "destroys": 0}], "skipped": []} -->
```

`A` offers `plan-set (N stacks)`; the destroy count you confirm is the sum
across members; the set is disruptive if any member is; a set posted for
an older head is ignored; a single-member set keeps the bare plan id.

**A ceremony** (a scripted operation the bot runs instead of a terraform plan, with its own dry run):

```
### ceremony `ceremonies/<file>.sh`

Ceremony-id: `<64 hex>`
Head: `<40 hex>`
Window: **disruptive**: …
```

`A` offers `/approve <ceremony-id>` and never adds `--confirm-destroys`.
A `### ceremony … : dry-run FAILED` digest is shown but never offered. A
disruptive ceremony is not queued: inside `ceremony_window` a plain
`/approve` runs it; outside it `A` offers only cancel or run now with
`--outside-window`.

**The command** dillodash posts (`approve_command`, default `/approve`):

```
/approve <64 hex>
/approve <64 hex> --confirm-destroys=<N>
/approve <64 hex> --outside-window="<reason>"
```

The whole comment body is the command, it starts with the command and a
literal space, `--confirm-destroys=N` is present exactly when the plan
destroys N ≥ 1 resources, and the reason has at least
`outside_window_min_reason` characters and no `"`.

The destroy flag's name is `confirm_destroys_flag` (default
`--confirm-destroys`): set it to the flag your apply bot reads the
destroy count from, and dillodash posts `<flag>=<N>` with it.

**Replies and outcomes** dillodash reads back, by their first line:

| Comment | Shown as |
|---|---|
| `**/approve refused:** …`, `**/approve not routed:** …`, `**/approve not dispatched:** …` | `/approve REFUSED — see the reply` on that plan; the refusal never gets the command highlight |
| `## Apply SUCCESS`, `## Apply SUCCESS (ceremony)`, `## Window apply VERIFIED` | applied (a ceremony's apply reports with the `(ceremony)` suffix) |
| `## Apply FAILURE`, `## Apply SKIPPED`, `## Apply CANCELLED`, `## Plan-set INCOMPLETE`, `## Ceremony FAILED` | what happened, and that re-posting the same `/approve` resumes. A report that names <code>Approved: \`&lt;id&gt;\`</code> is pinned to that id |
| `## Ceremony NOT RUN` | a gate refused it: read the comment before approving again |
| A rails refusal (``**Apply refused: the policy rails on `main` deny this plan …**``, or the report `## Apply REFUSED — the policy rails on main` with a `DENY` verdict line) that says `the plan binary destroys N resource(s); its digest said M` | `refused: the plan binary and its digest disagree on destroys`. `A` posts nothing: do not approve again; open an issue |
| ``**Apply refused: the policy rails on `main` deny this plan …**``, and the report `## Apply REFUSED — the policy rails on main` whose verdict line reads `DENY` | `refused: the policy rails deny this plan`. Next: merge a policy-input change in a PR of its own, then re-plan this one; if `main` gained a rule since the plan, change the stack. `A` still posts (when the PR body was the cause, restoring it and approving again works), but the confirm says the same plan is denied again otherwise |
| ``**Apply refused: the policy rails on `main` could not be evaluated …**``, and that report with any other verdict line, or none | `refused: the policy rails could not be evaluated`. Transient: re-posting the same `/approve` retries it |
| ``**Apply refused — `<stack>` at the approved head is behind `main`**`` | `refused: the approved head is behind main`. `A` posts nothing: update the branch from `main`, then re-plan |
| `## Apply REFUSED — saved plan is stale` | push to re-plan. `A` posts nothing: the same plan is refused the same way |
| `## Window apply FAILED verification … AUTO-REVERTED` | reverted: fix the change and push for a new plan. `A` posts nothing: the reverted plan is never approved again |
| `## Window apply FAILED verification … NOT reverted` | a human is paged. `A` posts nothing: re-run nothing until live state is known |
| `**Apply refused — …**`, `**Apply refused: …**`, `**Ceremony refused: …**`, `**Window item refused before apply …**`, `**Dropped from the maintenance-window queue (night of …):**` | pinned to the newest `/approve` before them; read the refusal before approving again |
| The window conductor's `**Queued for the maintenance window…**`, `**Scheduled** …`, `**Not scheduled tonight…**`, `**Rolled:** …`, `**Removed from the maintenance window** by @login` | queued (for which night), scheduled, not scheduled tonight (why), rolled (why), removed by @login; see [the window's protocol](maintenance-window.md#the-protocol-the-conductor-must-speak). After a removal, or a roll because the approval no longer validated, the card says `/approve again to re-queue` and `A` posts it |
| `Auto-generated apply-log entry` (anywhere in a comment) | a bot bookkeeping comment; never read as a digest |

A newer `/approve` or success clears an older failure. The `A` confirm
names the next step the last outcome asks for, and only a transient one
(a failed or skipped apply, an incomplete plan-set, a failed ceremony, a
rails check that could not run) says re-posting resumes it. When the same
plan cannot get past its outcome (stale, behind `main`, auto-reverted,
paged, a destroy count the binary and digest disagree on), the key bar
reads `/approve: re-plan first` (or `paged, re-run nothing`, or `don't
approve again`) and `A` says why instead of posting.

**The apply gate.** A commit status with context `gate_context` (default
`terraform/apply-gate`) in state success whose description starts with one
of `gate_done_prefixes` (`applied:`, `ceremony executed:`) means every plan
on the PR is applied. Such an open PR shows the gold chip
`applied, needs review`: the production branch is missing live config until
it merges, and `A` submits the review it is waiting for.

## When a digest is live

A digest is **not live** (shown dimmed with the reason, never offered) when
a newer digest exists for the same stack, when a later notice covers the
stack, when a plan-set trailer says its plan was planned for another head
than the PR's current one (the trailer's `head_sha`; without a trailer
naming the plan, when the digest predates the head commit's date), when its run is older
than the newest digest-bearing run on the PR, or when its run is not one of
the plan workflow's runs for the current head. The detail view fetches the
head's runs with one Actions call (`plan_workflow` names the workflow file);
when that returns nothing the check is skipped and the validator stays the
backstop. A stale `/approve` someone already posted is flagged loudly.

Hand-posted digests (`## Plan digest (hand-run …)` with the same `Plan-id:`
and summary lines but no `### plan` header) are attributed to their stack
through the skip notice they answer or a `terraform/live/<env>/<stack>`
path they mention, shown as hand-run, and never offered.
