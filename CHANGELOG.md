# Changelog

## [2.23.0] — 2026-12-10

The promote section reads a tier by its files: a change staging already
holds is no longer listed as waiting on the first tier, a bot's twin PR
into staging carries its first-tier PR, and a staging PR's body that
names a change it leaves out no longer marks that change promoted.

### Security

- **Built with Go 1.27.5**, which fixes GO-2026-7038, GO-2026-7049,
  GO-2026-7051 and GO-2026-7052 in `encoding/json`, `net/http` and its
  http2.

### Fixed

- **promote: a change staging already holds is no longer "on dev" for
  good.** Staging takes changes as squashes and cherry-picks, so a
  first-tier merge commit is never on staging's history, and a change
  that no staging PR named stayed listed after it shipped. A first-tier
  PR whose changed files staging's tip already holds (as the PR left
  them, or as the first tier's tip has them) is no longer listed; it
  counts as released when production holds them too.
- **promote: a bot's twin into staging carries its first-tier PR.** A
  bot that opens the same update into each tier names the branches
  alike (`deps/npm/dev/lib-2`, `deps/npm/stage/lib-2`); when nothing
  else names the first-tier PR, the staging PR by the same author opened
  within six hours of it carries it.
- **promote: a body that names a change it leaves out no longer carries
  it.** "#206 is not part of this unit" in a staging PR's body linked
  #206 as promoted. A body mention alone, in a merged staging PR, no
  longer carries a change when staging still holds, on every file the
  change touched, what was there before it.
- **promote: a PR with no net change is no longer "on dev".** A
  back-merge of what the first tier already holds has nothing to
  promote.

## [2.22.0] — 2026-12-09

A polish pass on what 2.21 added and on every write path: what a key
acts on is the row and the head you saw, a set approve approves only
what is on screen, and "no review needed" errs toward a review.

### Fixed

- **Every write acts on the row and head you saw.** An action's first
  read is the row as it was when you pressed the key: a row that left
  the list, or whose head moved, refuses with a notice instead of acting
  on its neighbor or on the new head (a release's stage row too). P
  merges a promotion only at the head its row listed, and its confirm
  names the SHA. Firing release-now again for a posted comment re-reads
  the head first, and a terraform `/approve` needs its head read again
  after the confirm, as release-now always did.
- **A set approve reads every mark and approves only what is on
  screen.** A mark on a PR that left the list is read at `A`: merged or
  closed, it is named and dropped; open, it is left out and named.
  A mark is of a head against its base, so a PR retargeted since you
  read it is left out, also when that happens while the confirm is up
  or while the set posts. A confirm that no longer fits (a resize, the
  room opening) is withdrawn with nothing posted, and the key that meets
  it does nothing else. Only whole approvals count as approved; a member
  whose `/approve` posted and whose review failed is named as such. A
  set of one names its PR.
- **"no review needed" errs toward a review.** A pending review
  request, or requests that weren't read, keep a PR among the reviews.
  A PR GitHub blocks no longer reads "no review needed" for part of a
  refresh, nor in a detail or set approve read made since the refresh.
- **A write that never left is a clean failure,** not "may have
  posted": a body that didn't encode, or a context that ended before
  the request went out.
- **A window manifest read in part says so** (more than the last 100
  comments): an early `/attend` may not count.
- **The your-turn table lines up** when a row's title is long: a title
  its row cut joins its section's columns, cut a little more; a title
  shown whole stays whole.

### Changed

- The demo shows the `no review needed` section and a set approve,
  with two new gallery shots.
- A first start shows a start card on reading the dashboard instead of
  the 2.0 key-migration note.
- Docs: the chip table, the help caption, the `[bots]` refusal, the
  CODEOWNERS read in auth.md, CONTRIBUTING's layout.
- CI's staticcheck also fails on code only tests use in a shipped file.

## [2.21.0] — 2026-12-09

Fewer approvals: a pull request that needs no review says so and stays
out of your turn, and a set of pull requests is approved in one confirm.

### Added

- **PRs that need no review sit apart.** On a branch whose rules ask for
  a code owner's review and no approvals, GitHub's review decision is
  empty whether a code owner is owed or not, so every PR there read
  `awaiting review` and was your turn. dillodash now reads the base
  branch's rules and `CODEOWNERS` and each PR's changed paths, and a PR
  with no owner for any file it changes moves to a `no review needed`
  section. It is not your turn, and its second chip says `auto-merge
  armed` or `auto-merge NOT armed` (red after ten minutes). `A` on one
  asks whether to approve anyway, defaulting to no. Every doubt counts as
  a review owed, and a merge GitHub blocks for anything but running
  checks has the last word. Only the repos under `[reviews] repos` are
  read.
- **A set approve: `m` marks, `A` approves the marked PRs.** `m` marks a
  PR at the head you opened; with marks, `A` in the list approves exactly
  those PRs in one confirm. A terraform PR gets the plain `/approve`
  that `A` posts when it asks nothing, then a review pinned to its head;
  any other PR a pinned review. A PR that would need a question (a
  destroy count, a reason, a choice of plans), moved since it was
  marked, or needs no review is left out with why and stays marked. A
  set too tall for the screen is refused; the first failure stops the
  rest and says what was posted. Esc twice clears the marks.
- A one-time card explains both on the first start of 2.21.

### Fixed

- **The CI tools build again with the archive decoder's security fix**
  (the decoder and the archive library move together).
- **The README keys test matches a letter's case**, so a wrong capital
  no longer passes through its lowercase twin.

### Changed

- CHANGELOG compare links for 2.12.0 through 2.20.0; CONTRIBUTING lists
  the fixture names in use and how a squash merge picks its author email.

## [2.20.0] — 2026-12-08

The third pass: what dillodash posts and opens, what it costs GitHub,
how a frame is drawn, and how a release is built.

### Fixed

- **A post that timed out never takes an old comment for the new one.**
  After an ambiguous failure, a post looked for a comment of yours with
  the same text from the last ten minutes, so a re-posted `/approve` or
  release-now could count an earlier one as sent, and release-now then
  dispatched that earlier comment. Only a comment that was not there
  before counts now.
- **A `/release-now` counts only from someone who may give it:** an
  approver of the release (also one whose approval was later dismissed),
  you, or a `[bots]` login. Anyone's used to read as the release being on
  its way, blocking your own `A`.
- **Manifests and commands from the conductor only.** A night's manifest
  must have the night's title and be opened by the conductor or a
  `[bots]` login, and the screen draws the same manifest `W` posts to. A
  manifest's item id is spliced into a cancel only when it is a
  well-formed id of that release.
- **Promotion PRs:** when several staging PRs name a change, the surest
  link wins (P's own branch, a `Promote #N` title, `#N` in the title,
  then the body); another repo's `#N` or a longer number never counts.
  `P`'s merge and tag confirms show the PR's title, a PR moved off
  staging is refused, and tags are re-read before a flip and after a
  write that timed out.
- `W` re-checks the cutoff after its confirm, not only before; a set's
  slot cancels that stop partway say which were sent.
- **Links:** waiting runs open only https links on your GitHub host, like
  failed runs and deployments; nothing opens or copies a link that is not
  http(s).
- **Terminal safety:** right-to-left overrides and isolates in a title
  are drawn as controls, so they can't reorder the row around them.

### Changed

- **Fewer GitHub reads.** The conditional-request cache keeps the URLs
  that answer 304 (it used to evict them first), bounded in entries and
  bytes. A failed release discovery waits ten minutes before trying
  again. Lease issues are read without their comments; a queued PR's
  comments are read again only when it changed (or after ten minutes);
  the stale-approval count reads one commit, not 250; organization
  searches fetch rows only for the PRs the list does not already have.
- **Faster frames:** about half the time and 40–60% fewer bytes
  allocated per frame, with byte-identical output.
- **Releases are built more carefully:** every GitHub Action is pinned to
  a commit (the build action was referenced by a branch), a release
  builds only a tag on main with a changelog section, after all of CI;
  CI also builds for FreeBSD, linux/386, linux/arm64 and windows/arm64,
  and its tools are pinned where dependabot updates them. SECURITY.md
  gives the exact command to verify a binary by hand.
- Tests: one fake clock for all of them, no sleeps on the clock, and
  much more coverage of the effects, the workflow core and the hygiene
  scanner.

## [2.19.0] — 2026-12-08

A second pass over everything the first one did not reach: what the
status line says while GitHub holds the refresh, how config pull and
update treat hosts, symlinks and other installs, and how text is
measured, cut and rendered.

### Fixed

- **An action's result shows during a rate-limit hold.** While GitHub
  held the refresh, the status line said so and nothing else: an action
  (which is never held) ran with no spinner, and its result or error
  went unseen. They come first now; the hold shows when nothing newer
  is up.
- **An action's error outlives the refresh it starts.** `D` and the
  handoff refresh right after failing, and that refresh wiped the error.
  A refresh takes back only its own error; a key puts an error away once
  it has been up a moment. "couldn't refresh #N" names the item that was
  read, not whichever is open when the answer lands.
- **X's run follower waits its turn.** For up to 45 minutes it wrote over
  later actions' spinners, results and errors, and tagged its messages
  with their rows. It speaks when the line is free, about no row.
- **The diff view re-wrapped every frame**; a one-row list showed its
  section header instead of the selected row; `D` and `x` read the
  selection twice; `z` raced the deploy reads.
- **Pagers:** a pager that ran and exited non-zero is said as such, not
  "couldn't start"; with `GH_PAGER=cat` the output waits for Enter.
- **A download that always fails** is tried three times per release, not
  every 30 minutes forever; an offline check is not a try.
- **`config pull` remembers the host** it pulled from (`--host`), and a
  bare pull, `config check` and the dashboard's freshness check read the
  config there. A config pulled from github.com keeps the stamp older
  releases read.
- **`update` brings every install current**, not only the running one: a
  stale gh extension beside a current binary is replaced too.
- **A symlinked config or binary stays a symlink:** pulls and updates
  write through to its target and keep its mode.
- `config pull --host H owner/repo --force` (a word between flags)
  works; `config check` prints each warning once; the SSH font hint
  prints once; an org config file that carries a pulled-from header no
  longer reads as "edited" on every pull; two backups in one second no
  longer collide; on Windows a `.prev` that is still running no longer
  blocks the next update.
- **Editors and pagers on Windows:** `EDITOR=C:\tools\vim.exe` keeps its
  backslashes; an unparsable `PAGER` warns instead of falling back
  silently; an unknown `DILLODASH_AUTO_UPDATE` value warns.
- **Config:** `waiting_runs` `repos = []` and `cache = ""` warn (they
  were taken silently); a `0` for a duration that means the default
  says so.
- **Markdown:** a comment in a PR template no longer swallows the text
  after it, and one that shows an example fence collapses whole; an
  inline ```` ```cmd``` ```` no longer opens a code block; link URLs keep
  their parentheses; tables with `|--|` separators render as tables;
  HTML lines and long fence labels wrap to the width.
- **Widths:** a tab or control character in a title is measured as it is
  drawn, so later columns stay on the row; Indic conjuncts, combining
  marks and emoji are measured and cut by one segmenter; the prompt
  edits whole characters (an accent or a skin tone no longer splits),
  and a long pasted reason no longer slows typing.
- **A maintenance window that starts in the spring-forward gap** opens at
  the instant the clock really reads, labeled so.
- At 40 to 60 columns the no-browser notice read `…` alone: it leads with
  the words now.

### Removed

- Interface methods, options and decoded fields that nothing read (the
  since-the-cut searches no longer ask for each PR's author).

### Changed

- Fuzz targets for the markdown renderer, the text cutters, config
  loading and the window and lease parsers run as ordinary tests.
- The private-terms scanner reads lines of any length.
- go-gh v2.17.1; grapheme segmentation by clipperhouse/uax29.

## [2.18.0] — 2026-12-08

A rate limit or a refresh cut short keeps what was on screen; reads stop
splitting for the wrong reasons; and what nothing used is gone.

### Fixed

- **A rate limit never blanks the releases section.** A rate limit on
  the lease read showed an empty section; on one repo's stage read it cut
  the section short at that repo; on a deploy read it left the later
  merged releases with no deploy state. Each now keeps the last good rows
  (a repo its last stage row, a merged release its last deploy read), and
  one warning says what is shown from before.
- **The maintenance window keeps its manifests when a refresh stops
  short.** A rate limit in any workflow cancels the others' reads; the
  window, finishing late, then showed no manifests, nights or window
  rows, and `W` said there was no manifest for the night. It keeps the
  last state as it was, commands just posted still marked, so `W` can't
  post them twice.
- **Waiting for a request slot is not a slow answer.** A list or search
  that queued behind the other reads for one of the eight request slots
  counted as slow, and its repo was read in parts on every refresh after.
  Only the time GitHub takes counts now, and a repo or search found heavy
  is tried whole again after half an hour.
- **Only a read GitHub ran out of time on is split.** Any GraphQL error
  with no data (a field an older server lacks, a response that does not
  decode) was retried as a light list and rows on every refresh, failing
  the same way each time. A timeout, a dropped connection, a 5xx or
  GraphQL running out of time or resources splits; anything else returns
  at once.
- **CI read through the Actions API says when it is stale.** A run in
  flight that could not be read again kept showing as running with no
  warning; the warning now says it is the last read.
- **A short repo's ref shows whole on a narrow screen.** At 80 columns
  "your turn" clipped `infra run 412` to `inf… run 412`.

### Removed

- **The fortress map's merchants, wagons and sleepers.** No workflow ever
  placed one, yet the legend listed them and the title row counted
  `0 merchants`.
- **`[update] channel`.** Nothing read it; stable releases are the only
  ones installed. A config that still sets it gets the unknown-key
  warning: delete the line.
- **The 2.0 key-move notices** (`a`, `c`, `t`, `p`, `R`). An unbound key
  does nothing, like any other.
- **Flags that did nothing are refused:** `glyph-test --icons` (it prints
  all three sets), `font check --force` (check only reads), and
  `--config`, `--repo` or `--trace-requests` with a demo (it runs on its
  own fixture, offline).

### Changed

- Docs: install steps in the order a new user needs them (sign in, the
  font, the demos), build from source, Windows defaults in `--help`, one
  name for the pull requests section, generic release-gate examples.
- Built with Go 1.27.4 (a standard-library fix; the dashboard runs no
  server and was not exposed). staticcheck runs every check except the
  doc-comment and naming style rules, and the code is about 230 lines
  smaller: duplicate helpers merged, functions nothing called removed.

## [2.17.3] — 2026-12-07

The review-request searches answer for a viewer with many open PRs to
their name.

### Fixed

- **Searches too heavy for one request are read in parts.** The searches
  behind `[reviews] requested_repos` and `requested_orgs` (and promote's
  open first-tier PRs) asked for up to fifty PRs each with their reviews
  and every check, three searches to a request. For a viewer whose review
  thirty PRs asked for, GitHub took eleven seconds and ended the request
  about half the time: the status line said
  `requested orgs: network error: timed out`, the PRs the search would
  have added were missing for that refresh, and `config check` failed
  with `requested orgs: FAILED: GitHub 504 Gateway Timeout`. As for a
  heavy repo's list (2.17.2), a search request that times out or gets a
  5xx is now read again on the same refresh in parts: which PRs the
  searches match first, then their rows, ten to a request. Searches that
  needed it, or took more than half the timeout, go straight to the parts
  until they find fewer than ten PRs. `--trace-requests` names the parts
  `t0` and `h0`.
- **A PR something else already reads costs no row.** The organization
  search drops the PRs of repos the list reads in full; read in parts, it
  drops them before asking for their rows. In the case above all thirty
  were such PRs, and the whole read came to one small request.
- **A part that fails is counted, never dropped**, as in the list:
  `requested orgs: couldn't read 4 of 23 PRs — r retries`.

## [2.17.2] — 2026-12-07

A repo with dozens of open PRs and dozens of checks on each loads again.

### Fixed

- **A repo too heavy for one request is read in parts.** The list asked
  for a repo's open PRs, their reviews and every check on each in one
  request. GitHub ends a request after about ten seconds, and a repo with
  36 open PRs carrying 25 checks each took eleven: the dashboard said
  `network error: timed out` on every refresh and never drew, while
  `config check`, which waits longer, sometimes passed. A list request
  that times out or gets a 5xx is now read again on the same refresh in
  parts: the repo's issues and PR numbers first, then the PRs ten to a
  request, a few at once. A repo that needed it goes straight to the
  parts from then on, and so does one whose request took more than half
  the timeout, until it has fewer than ten open PRs. A small repo is
  still one request. `--trace-requests` names the parts `l0` and `p0`.
- **A part that fails is counted, never dropped.** A request for ten PRs
  that fails is tried once more as two of five. What still cannot be read
  shows on the warn line, `couldn't read 4 of 36 open PRs — r retries`,
  beside the PRs that were read.
- **A PR list GitHub would not answer for is not an empty one.** When the
  repo came back without its PR list, the repo showed no PRs and no
  warning. The warn line now says `open PRs not read`.

## [2.17.1] — 2026-12-06

An Actions run reads `run 412`, never `#412`.

### Changed

- **A run's number no longer reads as an issue or a pull request.** The
  waiting-run and failed-run rows numbered a run `#412`, and "your turn"
  and the hint line put the repo in front, `infra#412`. That is how an
  issue or a pull request is written, and often one exists with that
  number, which `:` would open instead. A run now reads `run 412`, and
  `infra run 412` with its repo; a long repo is cut before ` run 412`,
  never the number. Messages keep GitHub's own naming,
  `deploy #412`, beside the workflow's name.

## [2.17.0] — 2026-12-06

Subdued mode: `z` holds the dashboard still, in grays, to the minute.
A release GitHub answers for in part lists, flagged, instead of
vanishing.

### Added

- **Subdued mode.** `z`, in any view, subdues the dashboard; `z` again
  brings it back. `--subdued` or `[display] subdued = true` starts that
  way. It is for a dashboard left open on a second screen, or for anyone
  who wants it quiet.
  - Nothing moves: motion is off, and the spinners `--motion off` keeps
    turning hold still.
  - Every color, the room's, the fortress's and Amos's included, turns to
    the gray of the same lightness. Gold turns to a light gray near
    white, so what needs a look is still the lightest thing on the
    screen, and bold. Every pair keeps its contrast ratio, or gains.
  - The header clock reads `2026-11-03 04:12 UTC  23:12 EST`. The
    countdowns, a release's `T-`, `T+` and settle, and a run's age show
    minutes. An idle dashboard redraws once a minute.

  The help's last line says whether it is on, and `config check` prints
  the display settings.

### Fixed

- **A release PR no longer vanishes when GitHub answers in part.** When
  one field of a pull request fails, GitHub returns that whole PR as
  null and names the field in its errors. The release read skipped it
  without a word, refresh after refresh, so a release waiting for
  approval could be missing from the board.
  - The read now lists the PRs by number too, and reads a nulled one
    again by its plain fields.
  - The row lists with the chip `read in part`, and "your turn" asks you
    to check it on GitHub (`o`). A whole-set approve leaves it out.
  - The warn line names it, and names any PR GitHub would not answer for
    at all.
  - An error under one check the token cannot read still hides only that
    check, and says nothing.
- **A PR into production that is no release is never `blocked` or
  failed.** A dependency bump into the production branch read
  `not a release` and `blocked: no gate line` side by side, its turn said
  a re-cut would clear it, and the summary counted it among the failed.
  The release job's gates are no longer read for it.
- **No `0 queued tonight`.** The summary read it beside releases whose
  rows said `queued in lane`. A count of nothing is left out, as every
  other summary count is.
- **A PR detail GitHub nulled the same way** says `GitHub would not read
  #N in <repo>: <error>` instead of "not a pull request".

## [2.16.0] — 2026-12-03

"Your turn" reads as one table: every row's chip starts in the same
cell, whatever kinds the section mixes.

### Changed

- **The "your turn" chips share one column.** The section mixes kinds,
  and each kind kept its own columns: a release's or a deploy's chip sat
  after a repo column, a review's right after its number, so
  `needs approval` and `awaiting review` zig-zagged down the section.
  The section is laid out as a table of its own now. No row in it has a
  repo column; each names its repo in its number (`web-portal#91`,
  `web-portal:release` for an environment, `acme/web-portal#91` when the
  repos span owners), the way a pull request's row already did, so every
  chip starts in the same cell. The hint line names the row the same
  way. As before, a view of one repo leaves that repo out.
- **A row that drops its repo column names its repo in its number.** In
  a view of several repos, a release, deploy, run or promotion row on a
  narrow screen showed a bare `#412`; it shows `infra#412`. A number too
  long for its column is cut in its repo (`web-po…#91`), never in the
  number, for pull requests and issues too; a long environment name is
  cut after the whole repo (`infra:production-e…`).
- **A long repo name shows whole on a wide screen.** The repo column grew
  to 24 cells at most, so a long name was cut even at 200 columns. It
  grows to 32 from 160 columns.
- **`re-review it`.** The hint for a re-review was cut at 199 columns
  ("it changed since you appr…"); the `re-review` chip already says the
  PR changed.

### Fixed

- **A review in "your turn" keeps its chip on a narrow screen.** At 80
  columns the review row dropped its `awaiting review` chip while every
  other row there kept its own. It keeps it now, and its title is cut
  instead.
- **An approved PR is not stuck while its required checks run.** A
  required check that runs after every approval held the PR at
  `approved · stuck` ("blocked: required check … is still running") for
  the few minutes it ran. While running required checks are all that
  holds it back, the PR reads as approved and the CI column shows the
  check spinning; it counts as stuck once one has run 30 minutes. A
  failed or missing check, a lacking review, a check whose start is not
  known, or a check list too long to have been read whole still counts
  at once.

## [2.15.0] — 2026-12-03

A branch that lives on, such as `main`, can be watched for a red run, and
a steady refresh no longer waits for the list before its preflight read.

### Added

- **Follow one branch's failed runs, such as `main`'s.** A `failed_runs`
  `branch_glob` with no `*`, `?` or `[` names one branch, matched exactly.
  Its row shows while that branch's newest run of the workflow failed,
  and the next run that passes clears it, so an old failure never sits on
  the dashboard once the branch is green again. Only that branch's runs
  are read (one request, with the listing's branch filter), so on a
  workflow that also runs on every pull request the branch's newest run
  is never pushed out of reach, and no "older runs went unread" warning
  appears. See [docs/workflows/failed-runs.md](docs/workflows/failed-runs.md).

### Changed

- **The preflight read goes out beside the list.** With
  `preflight_workflow` set, the terraform workflow read the preflight runs
  only after the list landed, so a steady refresh ended about the list's
  time after its other reads. The repos the last refresh read are now
  read again beside the list; a repo that gains its first unpassed head is
  read once the list is in. The number of requests is unchanged.

### Fixed

- **A pull request from a fork is not the repo's branch.** `failed_runs`
  counted a fork's pull request run as a run on the branch its head
  branch names, so a fork's own `main` could show as a failure on `main`,
  or clear one with a pass. Such runs are now skipped.
- **The release card no longer jumps back to setup mid-run.** A release
  job step whose name says no phase (a token, a revert gate, a role for
  the records) counted as setup wherever it ran, so the card went back to
  setup after verify, and a run that failed there said "at setup". Such a
  step now belongs to the phase of the step before it.
- **`config check` names each repo once on the `failed_runs` line**, not
  once per workflow followed there.

## [2.14.0] — 2026-12-03

A run that fails with no pull request behind it no longer goes unseen.

### Added

- **A failed run with no PR behind it stays on your turn.** Some work
  reaches its base branch through a workflow instead of a pull request: a
  lander checks a pushed branch, moves it on and deletes it. When such a
  run failed, nothing on the dashboard said so. The new `failed_runs`
  workflow follows chosen workflow files and lists each branch matching
  `branch_glob` whose newest run failed, timed out or could not start, for
  as long as the branch exists. A run started by a dispatch runs on the
  default branch, so a word of its title (its run-name) names the branch;
  any other run's title is never read. Deleting the branch, or a newer run
  on it that does not fail, clears the row at the next read. `o` opens the
  run. Two reads per followed workflow every `every_secs` (default 300,
  floor 60): its newest runs (a page of 100, more only while a page ends
  inside `lookback_hours`), and the branches under the glob's fixed prefix
  (one read however many entries share it). See
  [docs/workflows/failed-runs.md](docs/workflows/failed-runs.md).

## [2.13.0] — 2026-12-03

Fast and quiet. A dashboard you are not watching costs next to nothing, a
refresh asks GitHub for a third less, and a narrow terminal loses whole
words, never letters.

### Changed

- **A dashboard you are not watching costs next to nothing.** The header
  clock's hundredths held every frame at 30 a second, so a dashboard left
  open used about a fifth of a CPU core all day. They now run while the
  terminal has focus (or never reports it) and a key came within
  `idle_after_secs`; away or idle, the clock shows whole seconds at the
  same width and the dashboard wakes once a second. Focus or a key brings
  the hundredths back on the next frame.
- **A frame costs 2.5x less to draw** (240x70: list 2.14 → 0.84 ms,
  detail 2.07 → 0.89 ms, help 3.42 → 1.30 ms). Text is split only at
  grapheme boundaries, with a fast path for plain ASCII, and each style's
  escape codes are worked out once instead of styling every run again on
  every frame.
- **A refresh asks GitHub for much less, and your turn is not held up.**
  Counted on a test dashboard of two review repos, eight requested repos and
  their organization, four promote repos, release PRs and waiting runs:
  the first load went from 82 requests (27 GraphQL) to 69 (14 GraphQL),
  and a steady refresh from 53 (27 GraphQL) to 36 (14 GraphQL).
  - Promote searches all its repos at once: four searches a refresh,
    not four per repo. After the first load it asks only for what
    merged since its last search, and reads everything again every
    hour and on `r`.
  - The releases, their CI and the review list's CI no longer wait for
    promote to finish; the waiting runs are read from the start of the
    refresh; the release lease and each repo's staging summary are read
    side by side.
  - Each live poll runs at its own pace, only when due, and alongside
    the others. A rate limit on one poll still pauses the dashboard, but
    no longer drops the other polls' news. Because they run side by
    side, each poller may send its first request in the cycle a rate
    limit lands; then all pause.
  - With `requested_orgs` covering every `requested_repos` owner, the
    requested repos are not searched a second time (unless the
    organization's search comes back cut short or one of its searches
    fails). Discovery's environment reads are conditional (free when
    nothing changed), and a deploy that succeeded is read again after
    `refresh_secs` and a minute, not two minutes (a failed or canceled
    one still after two minutes, so a re-run shows soon).
  - The dashboard's in-memory caches hold only what is on screen.

- **Breaking for scripts: `config check` exits 2, not 1, when you are not
  signed in and for the starter's placeholder repo**, as `help` says of
  sign-in and config problems. A script that treated 1 as "not signed
  in" must read 2.
- **A night nobody is expected to attend reads `not an attended night (W
  attends tonight anyway)`.** One approval covers the night, so nothing
  waits for an attendee.
- The workflow docs list `attend_command`, `release_command`,
  `cancel_command` and `tz_label` (`maintenance_window`) and
  `confirm_destroys_flag` (`terraform_approve`), with their defaults.

### Fixed

- **Nothing is cut mid-word without an ellipsis.** A window's header, the
  fortress's tallies and its messages, a menu entry, a row and a status
  message now drop whole parts, least important first, or end on `…`. A
  chip shows whole or not at all, and a long menu entry wraps onto a
  second line instead of running off the box.
- **Rows at 80 columns keep their parts together.** In a PR's detail,
  `+84 −12 in 2 files` and `CI √√√` move to the next line whole; the
  filter prompt fits on one line; in the help, a key stays on the line of
  the words it goes with, and `/approve <id>` stays in one piece.
- **A section's rows line up.** In each section, the chip, the author and
  the title start at the same column on every row, whether it is a run, a
  release, a PR, an issue or a deployment, as long as no title loses a
  letter to it: a row whose title would be cut keeps its own layout. An
  issue's label chip uses the room no title needs (`category:security`,
  not `category:securi…`).
- **`W` shows on the night's manifest.** Open the manifest issue and `W`
  leads the key bar and the hint, and its menu no longer offers to open
  the manifest you are already reading.
- **A message about one row goes when you move to another.** What a key
  on a row said (`deploy #412 has no jobs yet`) goes when the cursor
  leaves that row, and the hint for the new row (`→ … your move`) comes
  back. A next step a workflow points you at, and a refusal from a
  background check, stay.
- **Enter on a waiting run opens the run on GitHub**, as `o` does,
  instead of a message whose address was cut off. On a host with no
  browser (over SSH) it shows the run's whole URL and copies nothing
  (`y` copies). A deployment's row and the stage row keep their own
  Enter, which says what they are. A URL in a status message is shown
  whole or not at all.
- **A run is named by the number on its row** (`deploy #412`), not by
  its internal id.
- **`:` with a number nothing lists looks in every followed repo** in one
  request, and says so when none has it: `no PR or issue #9999 in
  acme/infra, acme/web-portal`. A repo your token cannot see is skipped
  and named.
- **The command line checks what it is given.** `--demo` refuses a
  wrong `--icons`, `--motion` or `--theme` as the dashboard does;
  `glyph-test --icons wat` exits 2; a mistyped flag is quoted as you
  typed it (`--bogus`), without the config file's path in front; and
  `config check --help`, `config pull --help` and the other subcommands
  print their own help.
- **`config check` after `config init` names the starter's `acme/infra`
  as the placeholder to replace** instead of trying to reach it, and still
  checks that you are signed in, so one run reports both.


## [2.12.0] — 2026-12-03

Safety, and reading what the pipeline says. Every write was re-checked against what it acts on, and every comment the release and approval pipeline posts reads as what it means.

### Added

- **`preflight_workflow`** (`[workflows.terraform_approve]`, off by
  default) names the workflow that must pass on a PR's head before the
  validator takes an `/approve`. A row whose preflight is running or
  failed says so, and so does the plans card. `A` explains and posts
  nothing until preflight passes. When it does not know the verdict, it
  reads the head's runs first rather than guess.
- **`refuse_conflicting`** (`[workflows.terraform_approve]`, off by
  default): on a PR that conflicts with its base, `A` says to rebase
  first instead of posting an `/approve` the validator would refuse.
- **`required_line`** (`[workflows.release_pr]`, a regular expression
  matched per line, off by default). A release whose body has no
  matching line reads blocked, `no gate line`, the way a `blocked_line`
  does: on its row, in its turn, in the NOW confirm, and left out of the
  whole-set NOW. A waiver line does not clear it. It never applies to a
  hotfix, and **`required_line_repos`** limits it to the repos your
  release job gates.
- **A release that conflicts with the production branch reads
  `blocked: conflicts with main`** before NOW and is left out of the
  whole-set NOW.
- `config check` lists what `A` checks before it posts and what reads a
  release blocked.
- **`reverted_label`** (`[workflows.maintenance_window]`, default
  `window:reverted`): the label the conductor puts on a release that failed
  verification and was reverted at the runtime, read beside
  `applied_label`, `failed_label` and `pending_label`.

### Changed

- **`A` says what the last outcome asks for, not always "re-posting
  resumes it".** Only a transient outcome (a failed or skipped apply, an
  incomplete plan-set, a failed ceremony, a rails check that could not
  run) says re-posting the same `/approve` resumes it. A rails deny says
  to merge the policy-input change on its own and re-plan (or change
  the stack, when the rules gained one). A stale plan, one whose
  approved head is behind `main`, an auto-reverted one, a failed
  verification that paged a human, or a plan whose binary destroys
  another count than its digest said is not posted again: the key bar
  reads `/approve: re-plan first` (or `paged, re-run nothing`, or `don't
  approve again`) and `A` says what to do instead.

### Fixed

- **Release NOW re-reads the head before the command, every time.** `A`
  on a release you approved earlier, and the whole-set NOW, posted the
  release-now command without reading the head again, so a push after
  your approval would have released code you never reviewed. Every
  release-now post now reads the head after your answer, and refuses
  when it moved, can't be read, or the PR merged or closed meanwhile.
- **A rate-limited team read is no longer remembered as "can't read the
  team".** One secondary rate limit turned `approvers_team` off (or,
  strict, refused every post) until a restart. A "not a member" answer
  now stands for ten minutes, so being added to the team needs no
  restart.
- **A review approval that failed after `/approve` is offered again.**
  After a 5xx, timeout or rate limit, `A` offers the review the merge
  still needs, beside the plans, until GitHub shows it.
- **A timed-out dispatch says it may have gone, never NOT.** `X` and the
  release-now refire no longer invite a second run or a hand merge; they
  watch for the run. `X`'s follower skips the runs that were there
  before it, instead of trusting the local clock.
- **A go/hold flip can't leave a unit untagged.** The new tag goes on
  first; a unit carrying both reads held, as the release cut reads it,
  and `P` finishes a flip that stopped halfway.
- **Self-update checks the attestation against the release's own tag**
  (`--cert-identity …/release.yml@refs/tags/<tag>`).
- A minimum reason length of 0 is raised to 1 with a warning, and an
  approval recorded with no head counts for no head.
- **A canceled duplicate run no longer reads as a failure.** Two runs of
  one workflow started together, one canceled by its concurrency group,
  showed `× <check>` on a release beside the run that passed. In a CI
  cluster (the Actions route and the check rollup) a canceled run now
  gives way to a sibling of the same workflow and check started near
  it; one canceled well after (a hung job) still shows. A tier counts
  only push runs on its own branch.
- **`--trace-requests` writes a line for a failed or rate-limited
  GraphQL post** (`"error": "rate limited"` or `"error"`), which it
  dropped before.
- **The last gate line decides.** With several verdict lines in a
  release body (the lines `required_line` matches), the last one is the
  verdict, as the release job reads it: an earlier `BLOCKED` followed by
  a `pass` no longer reads blocked.
- **The blocked line is the line that matched.** A release body that
  quoted the blocked text earlier in a sentence showed that sentence
  instead of the gate line.
- **A plan the policy rails refused reads refused.** The apply
  workflow's `**Apply refused: the policy rails on main deny this plan**`
  and `… could not be evaluated` comments, and its `## Apply REFUSED —
  the policy rails on main` report, were missed, so the plan card kept
  reading `/approve posted`. The card now reads `refused: the policy
  rails deny this plan` (or `could not be evaluated`).
- **The plan card follows a queued plan through the window.** After a
  plain `/approve` queued a disruptive plan, the card stayed on
  `/approve posted`. It now reads the window conductor's comments:
  `queued for the window, night of …`, `scheduled for tonight's window`,
  `not scheduled tonight: … (why)`, `rolled: …`, or `removed from the
  window by @…`. A removal, or a roll because the approval no longer
  validated, says the approve no longer stands, and `A` approves again.
- **A plan whose window classification failed no longer "applies at
  once".** A digest's unbolded `Window (…): classification unavailable`
  line was read as no verdict, so `A`'s confirm said the plan applies at
  once. The card now shows `classification unavailable`. With the
  maintenance window on, `A` treats it as disruptive and not revertible
  (queue, or apply now with `--outside-window`); without it, the confirm
  says the dispatcher classifies it again (fail-safe: an attended
  night). A plan-set with an unclassified member and no disruptive one
  reads unclassified.
- **A release whose deploy is still waiting no longer reads released.**
  The release job's `## Release merged; the deploy is WAITING: no deploy
  run has started yet` and `… the deploy run is still running` comments
  were missed, and its run ends green on them, so the row read
  `released`. It now reads `deploy waiting: no deploy run yet` or
  `deploy still running`, and is followed until a later outcome comment
  settles it.
- **A release reverted at the runtime reads `reverted`.** The `## Release
  FAILED VERIFICATION and was REVERTED at the runtime` comment was
  missed. The row now reads `reverted`, a failure, and says what comes
  next: an approver merges a revert PR into the production branch, and
  until then a push to it redeploys the release.
- **A release the lane holds says why, and a crash hold asks nothing of
  you.** A held release always read "a release ahead of it in the lane
  did not verify". It now shows the lane's own cause. A hold because the
  lane itself crashed, which the lane resumes on its own, reads `held ·
  lane crashed` and is the lane's turn, so nothing urges a second
  `/release-now`; the lane's `Resumed` comment puts it back in the
  queue. A release waiting behind one whose deploy is pending reads
  `waiting behind … (deploy pending)` until that one has its verdict.
- **A plan made for an older head no longer looks live.** A digest's
  staleness rested on the head commit's date (in the list always, and on
  the card and `A` whenever the head's plan runs could not be read), so a
  commit made before the digest but pushed after it left the old plan
  looking live. When the plan-set trailer (which records the head each
  plan run planned) names the plan, its head sha now decides, in the
  list, on the card and for `A`.

### Dependencies

- bubbletea 2.2.0 and x/ansi 0.12.0.

## [2.11.1] — 2026-12-01

### Fixed

- **A release merged after its refusal no longer reads `release
  refused`.** When the release job refused a command and the PR was
  merged anyway (by hand, so outside the release job), the row kept the
  refusal, which hid the merge. It now reads `merged, not released`, a
  failed turn: nothing ran or verified it. The card keeps the refusal's
  reason.

## [2.11.0] — 2026-12-01

**A refused release says why, and a release its own body says will be
refused is flagged before you post.**

### Added

- **`blocked_line` and `unblocked_line`** (`[workflows.release_pr]`,
  regular expressions matched per line, off by default). A release whose
  body has a line matching `blocked_line` (a gate the release tooling
  wrote as BLOCKED) and none matching `unblocked_line` (a waiver) reads
  `blocked` on its row before anything is posted. Its turn shows the
  line and that a fix or an unblocking line clears it, `A`'s NOW confirm
  warns that the release job will refuse it, and the whole-set NOW
  leaves it out with the line as the reason. dillodash never edits the
  body.

### Changed

- **A refusal says why.** A refused release's turn and hint carry the
  first sentence of the release job's reason (`release refused: … is
  BLOCKED by gate 4 …`) and the next step: fix what it names, then `A`
  posts the command again. The hint no longer offers `x` and `X`, which
  do not apply to a refusal; the card's outcome line keeps the whole
  reason.
- The release read fetches each release PR's body (no extra GraphQL
  points).

## [2.10.0] — 2026-12-01

**A polish pass, two new views and a public repository that keeps its
private names out of every text it publishes.**

### Added

- **A job no runner picks up says which runner it waits for.** A run
  quiet past `no_runner_after_secs` (`[workflows.release_pr]`, default
  600, 0 off; promote has its own, release_pr's by default) gets a jobs
  read. A job still queued with no runner reads `no runner has picked it
  up in 30m · wants self-hosted, acme-gpu (group …)` on the run row, and
  `no runner · 30m` on the deploy chip, the turn and promote's tier chip,
  instead of `deploying` and then `stuck?`. A run that has its runner is
  read once while it does not change, not on every poll; a job held back
  behind a busy sibling of the same kind is not called starved; a run
  that is really stuck still reads `stuck?` first.
- **`[workflows.deployments]` follows chosen environments' newest
  deployment for days.** One row per repo and environment: its newest
  status, ref, author, age and description, with no timeout. An
  unfinished deployment (queued, pending, in progress, waiting) whose
  newest status is older than `stale_after_hours` (default 48) reads
  `stale · 3d` and is your turn; a finished one never is. `o` opens its
  log on the GitHub host, else the environment's history (a status's
  other links are shown, never opened by a key). Two calls per
  environment, only every `every_secs` (default 900), at most four
  environments at once. `config check` warns on a repo it cannot read.
- **`W` on a night's manifest, opened.** An issue opens in its own view,
  where `W` did nothing; it now opens the window menu there, and the key
  bar offers it.

### Changed

- **The demo night is one `A`.** `--demo-night` replays a night with
  `set_approve` and `server_lane`: one `A` and one reason release the set
  in lane order, the migration's manifest slot is canceled in the same
  flow, the migration reads `queued in lane` while the portal releases,
  then `D` approves its prod. The demos' window is 22:00 UTC, and demo
  heads read like real shas. The gallery's night shots are new.
- **The set's words.** `A`'s title says when the whole release can go
  together; the confirm no longer says "approve" when every approval
  stands; one slot is one place, named with its exact `/window-cancel`.
  A release queued in the lane has no countdown, and its countdown and
  timeout count from when the lane takes it: the last release of a set
  no longer reads "over by", or "lost track" while it deploys.
- **The help says what `A` does here:** "queues it for the window" only
  where approvals queue, the set only with `set_approve`, and the lane's
  chips (`queued in lane`, `held · A`) with `server_lane`. `config check`
  says whether `set_approve` and `server_lane` are on.
- **dependencies:** bubbletea 2.1.2, lipgloss 2.1.1, x/ansi 0.11.10,
  x/term 0.48.0, x/image 0.48.0.

### Fixed

- **Promote: a re-run that passes clears `stage ✗`.** A commit's runs
  were cached for good once they had all completed, so "re-run failed
  jobs" (same run id, attempt 2) was never seen. A passing commit is now
  cached 15 minutes, a failing one read every refresh (free when
  unchanged), and `r` reads them all again.
- **Promote: a pull request's run no longer stands in for the tier's.**
  A release PR from `stage` has the same head commit, so its CI (canceled
  by a re-cut) read as stage's failure. The tier chip counts the branch's
  own runs (GitHub's dynamic runs too, except Pages, which is a deploy);
  a canceled or skipped run gives way to an older one that did
  something; alone, a canceled deploy reads `stage · deploy canceled`
  and is surfaced, since nothing redeploys it by itself.
- **A canceled release reads "canceled"** (it read "cancelled"), and a
  canceled release or deploy ends with a neutral mark, not the pass mark.
- **The detail cache keeps the refresh's read after an action.** An
  approval's own re-read and the refresh it starts both see the write;
  when the refresh's landed first it was dropped (and a test was flaky).
- **Docs that disagreed with the code:** what dillodash writes
  (`auth.md`, `SECURITY.md`), `set_approve`'s conditions,
  `idle_after_secs`, waiting runs' `poll_secs`, promote's permissions,
  stale key names, the files dillodash writes.

### Removed

- **`config migrate`** and the legacy INI discovery: the predecessor tool
  is retired.

### Repository

- CI reads PR text from the event file, never through a step's `env:`
  (the log prints those), and reports hit counts only. The new
  `text-hygiene` workflow scans the maintainers' issue, comment and
  review text and labels a hit `needs-scrub`. main's push scan no longer
  fails on GitHub's own `Co-authored-by` trailers.

## [2.9.0] — 2026-11-25

**One approval releases the whole set.** With `set_approve`, `A` on a
release offers every release that is ready in one confirm, in lane
order, for tonight's window or NOW with one reason.

### Added

- **`set_approve`** (`[workflows.release_pr]`, default off): `A` leads
  with `approve the whole release (N)` and `release the whole set NOW
  (N)` when two or more releases are ready. The confirm lists each
  release with its head, the ones your approval covers, and the ones
  left out with the reason. NOW posts no command when any review fails,
  and stops at the first command that fails.
- **`server_lane`** (default off), **`lane_queued_label`** and
  **`lane_held_label`**: for a manifest repo that releases posted
  commands one at a time in lane order. NOW no longer asks while another
  release is on its way; a release waiting its turn reads `queued in
  lane`; one held because a release ahead did not verify reads `held ·
  A` and is on your turn.

## [2.8.0] — 2026-11-24

**The cursor stays where the work is.** It starts on your next move,
comes back to the next one when you finish one, and no longer jumps
when the list changes under it.

### Changed

- **One rule places the cursor** each time the list is rebuilt (a
  refresh, a write, the filter, `s`):
  - **A move that is done** (its row leaves `your turn`) puts the cursor
    on the next row of the section, or the one before when it was the
    last. Before, it followed the item down to its own section. Only an
    emptied section sends the cursor there now.
  - **A row that leaves the list** (merged, closed, hidden) puts the
    cursor on its neighbor in the same section. Before, it landed on
    whatever row took its place, often in another section.
  - **Until a key places it,** the cursor follows the head of `your
    turn`, not only on the first load.
  - **Idle** (`idle_after_secs` without a key): a cursor outside `your
    turn` goes back to its head. A cursor on one of your moves, in a PR,
    under a filter, or behind the help or a pager stays where it is.
  - **A question open about the row** (a confirm) or an action in flight
    keeps the cursor on that item, so the highlighted row is always the
    one the question names.
  - **Rows arriving or leaving above the cursor** leave its row on the
    same screen line.
  - **The filter** keeps the row while it matches, else goes to the
    first match. The row it started from comes back as soon as it matches
    again (a typo, then a backspace), and Esc in the prompt puts the
    cursor back on it.
  - **A restart (`U`)** restores the copy the cursor was on, the `your
    turn` copy or the item's own row. The first restart into 2.8 comes
    from 2.7, which doesn't record it, so that one lands on the item's
    own row.
- **A `your turn` row stops short of its key's chip.** The chip
  (`D  approve prod`) was drawn over the end of the row, cutting the
  title mid-word. The row now ends on an ellipsis before it, and the
  section's columns fit the room the chip leaves, so a column drops
  before the title is crushed.
- **US spelling** throughout the copy, help and docs (canceled, labeled,
  color). Config keys and values are unchanged.

## [2.7.0] — 2026-11-24

**Whose move is it.** Every row says whose turn it is, what is yours is
pinned at the top with the key that does it, and the dashboard spends
GitHub's budget only on a screen someone is reading.

### Added

- **Your turn.** A row is your move only when nothing happens until you
  act. That covers a deploy waiting on an environment you approve (and not
  on automation), a release that needs your approval (not your own), a
  review requested of you, a promotion of yours that is ready to merge,
  and your own PR stuck on something only you can clear. Everything else
  is running, waiting on someone named, failed or done.
  - **The `your turn` section** is pinned at the top with a copy of each
    such row, most pressing first, each ending with its key and verb
    (`D approve prod`). With nothing to do, one line says so, and what is
    running or waiting instead.
  - **The cursor** starts on its head.
  - **`n` / `N`** walk it.
- **The summary row** counts moves in fixed words: `3 on you: 2 deploys ·
  1 release`, `1 running, lands ~23:20`, `4 waiting on others`, then
  failed, CI, the window's queue and issues.
- **The hint line** says the move for the selected row, how long it has
  waited and `n next (2 of 5)`. On a row that isn't yours, it says what
  happens, who it waits on, and where `n` goes.
- **A release card** opens with a `next:` line.
- **The terminal's title** says what waits on you (`[display] title`).
- **Waiting runs discover their repos.** `repos = "auto"` is the new
  default: every repo of the organizations with an environment that needs
  a reviewer, kept `discover_ttl_secs` in memory and on disk. A list reads
  exactly those repos, and `config check` names any gated repo it leaves
  out.
- **Request accounting.** Every request is counted by who asked, with
  GraphQL's points.
  - The header meter shows the tighter of the REST and GraphQL budgets.
  - The help ends with this session's calls, free 304s, points per hour
    and the biggest spender.
  - `--trace-requests FILE` writes a JSON line per request.
- **A one-time card** on the first start of 2.7 says what changed.
- **Attention.** `[display] idle_after_secs` (300): idle, the refresh runs
  half as often and polls every 2 min. Out of focus, a third as often
  (at most 15 min), with polls every 5 min. A key or the focus coming back
  refreshes at once.
- **Budget governor** (`[github] budget_governor`, on). It slows
  everything in proportion while the budget runs ahead of its hour, pauses
  the polls below 15 % and holds the refresh to at least 10 min below 5 %.
  Actions are never held.

### Changed

- **A deploy is followed by the poll, not by whole refreshes.** A merged
  release whose deploy waited or ran pulled a whole refresh in every
  30 s, about 6,900 GraphQL points an hour for as long as it waited. Now
  the poll reads the merge commit's runs while the deploy runs or waits on
  automation, and a phase change pulls one refresh. Measured on a real
  config: 917 points an hour, down from 6,880.
- **Waiting runs** poll at `poll_secs` only while one waits on you, or for
  15 min after a run starts waiting or you act; every 2 min otherwise.
  They also honor automation's grace (`waits: prod · automatic`), as
  release rows do.
- **`D`** is offered exactly when a deploy waits on you, under what it
  approves. It is no longer offered on a run waiting on somebody else, or
  on a deploy that only runs.
- **A promote change** reads its waiting run's environments, so its
  `waits · D` is gold only when the wait is yours. The run is listed once,
  on the change.
- **Gold is your move only.** A held or untagged staging unit and a bumped
  release are no longer gold.
- **Your own release** no longer counts as needing you.
- "waiting approvals" is now "deploys waiting", and "need you" is now "on
  you".

## [2.6.0] — 2026-11-23

**The release runs itself; the dashboard keeps up.** Units are tagged and
release PRs cut by an automation, the release repos can tell the manifest
repo themselves, and a window's app lane starts each release as soon as
the one ahead is done. dillodash follows all three.

### Added

- **`release_now_dispatch = "comment"`.** Beside `true` and `false`: the
  release repo's own `issue_comment` workflow fires the dispatch, so
  release NOW posts the command only. The row is on its way from the post;
  `A` offers the dispatch by hand, once, only after five minutes with no
  run, and `M` opens at the same five minutes. `config check` looks in each
  release repo for a workflow on `issue_comment` that mentions the
  command, and reports without failing. `false` still turns the dispatch,
  its refire and the `M` gate off.
- **Go units waiting.** An approved release keeps its cut (a re-cut would
  dismiss the approval), so its row says how many newer go units on
  staging wait for the next one: `2 go units waiting`.
- **The manifest's estimates.** An item's `T_s`, `settle_s`, `lane` and
  `lane_order` drive the countdown, the settle meter and the lane's
  order, falling back to `apply_budget_mins`, five minutes and the
  config's `lane_order`. `A_s`, `R_s`, `samples` and the rest are read too;
  a manifest without them reads as before.
- **`## Deployed — verifying`.** The release job's word at deploy success
  starts the settle meter, and with the run out of sight the release reads
  *verifying*. It is never an outcome, and is believed only from a bot with
  a link to a run of the manifest repo.

### Changed

- **Tagging is automatic.** `P` on a staging unit flips its tag (go to
  hold, hold to go) and says tagging is automatic; on an untagged unit it
  says how the tag will come and writes nothing. A tag that already
  exists when `P` writes it (the automation got there first) is re-read
  and named, not an error. An untagged unit's chip is neutral, `awaiting
  deploy` or `awaiting tag`, or `deploy failed`. A go unit's note says the
  auto-cut follows, or that it waits for the next cut when the release PR
  is approved. `[workflows.promote] tag_by_hand = true` restores tagging
  by hand for repos nothing tags.
- **An estimated start is an estimate.** On an event-driven lane
  (`start_is_estimate`) a release reads `scheduled est. 23:20`, `waiting
  in lane` while the item ahead runs, never `slot passed` while it does,
  and is followed from well before the estimate. Its clock starts at
  `dispatched_utc`. `W`'s `/window-cancel` counts only a dispatched item
  as started, as the conductor does, and the night's timeline marks an
  item where it was dispatched.
- **A lease holder may be an automation's name** (`app[bot]`,
  `workflow:nightly-cut`, `nightly-cut/run-1234`), up to 64 characters,
  still one word.

## [2.5.0] — 2026-11-17

**Nothing you have to remember.** A review request shows in whichever
repo it is, a blocked merge says what it waits for, and the stage row
names who is running the release.

### Added

- **Review requests from a whole organization.** `[reviews]
  requested_orgs = ["acme"]` runs the three review-request searches over
  the organization, so a PR that asks for you shows without its repo
  being listed. Repos read in full are left out, every reference then
  carries its repo, `:` takes a repo as its row shows it, and `--repo`
  drops the organizations with the other lists. ([#97], [#103])
- **A blocked merge says what it waits for.** The stuck chip, `M` and
  the promotion merge read the base branch's rules and name the required
  check that failed, still runs or never reported, or the review that is
  owed: `blocked: required check "build" hasn't reported`, `needs a code
  owner's review`, `changes requested by carol`. A review is named only
  when GitHub says one is owed (or, where the branch gives no verdict,
  when nobody approved and every required check is in); a check is
  called unreported only when the whole check list was read; two runs of
  one check that disagree are left out. Rules that can't be read leave
  the general text. ([#98], [#104])
- **Who is running the release.** With `[workflows.release_pr]
  lease_label`, an open issue carrying that label can say who is cutting
  which repo's release. The stage row's tail starts `lease: carol 42m`,
  `P` names the holder before merging into that repo's staging branch as
  anyone else, and with no release open yet the counts read `since the
  lease`. Broken entries are skipped with a warning; nothing is blocked.
  ([#99], [#105])

### Changed

- **One author column width for every section**, set by the widest
  author or run actor on screen. ([#100], [#107])
- **The demo night has one environment people approve**: production's
  migration. Nothing below production waits in it. ([#101], [#108])
- **Merge methods.** A repo spelled twice in `[merge] methods` is an
  error; a rebase into the promote workflow's staging branch warns (the
  unit's number is then on no commit); `P` falls back to the same method
  as `M`. ([#102], [#106])

[#97]: https://github.com/solcyber/gh-dillodash/issues/97
[#98]: https://github.com/solcyber/gh-dillodash/issues/98
[#99]: https://github.com/solcyber/gh-dillodash/issues/99
[#100]: https://github.com/solcyber/gh-dillodash/issues/100
[#101]: https://github.com/solcyber/gh-dillodash/issues/101
[#102]: https://github.com/solcyber/gh-dillodash/issues/102
[#103]: https://github.com/solcyber/gh-dillodash/pull/103
[#104]: https://github.com/solcyber/gh-dillodash/pull/104
[#105]: https://github.com/solcyber/gh-dillodash/pull/105
[#106]: https://github.com/solcyber/gh-dillodash/pull/106
[#107]: https://github.com/solcyber/gh-dillodash/pull/107
[#108]: https://github.com/solcyber/gh-dillodash/pull/108

## [2.4.0] — 2026-11-17

**Who has to act.** For teams whose branch rules ask for a review only
on the way into production, and whose release job approves its own
deploys: `M` merges where no review is asked for, an environment that
automation approves is left to it, the stage row says what merged since
the release was cut, and the window asks for attendance only on the
nights someone attends.

### Added

- **An environment that automation approves is left to it.** When a
  `[bots]` login is among a waiting environment's required reviewers, a
  merged PR's deploy reads `waits: prod · automatic`. It is not announced
  or counted as yours, and `D` leaves the key bar. Past
  `deploy_auto_grace_secs` (`[workflows.release_pr]`, 300; 0 leaves
  nothing to automation) it becomes `approve: prod` like any other wait.
  `D` works throughout: with nothing else to approve its question says
  who is expected to approve, and with another environment that is yours
  it approves that one and names the one it left. An environment reviewed
  only by people is yours at once, and so is every run in the waiting
  approvals section. ([#93])
- **The stage row says what merged since the release was cut.** While a
  release is open and the promote workflow names the first tier, the
  `stage:` line ends `since the cut: +3 dev, +1 stage · dev ≠ stage`:
  the PRs merged into each branch after the release's head landed on
  staging, however they were merged, and whether the two branches hold
  the same content (their root trees, so a squashed promotion reads
  equal). `enter` on the line gives the verdict and names the PRs. A
  read that fails leaves the tail off and warns. ([#94])
- **`[merge] methods` per base branch.** A repo's value may be a table,
  `{ default = "merge", stage = "squash" }`, so a repo can squash into
  its staging branch and still merge its release with a merge commit. A
  squashed promotion keeps the PR's number on its subject, which is how
  the unit and its tag are found. ([#92])
- **`attended_days`** (`[workflows.maintenance_window]`, e.g.
  `["tue", "thu"]`): only those nights ask for the attend command.
  Another night says `not an attended night — held items wait for Thu`
  and still takes the commands. Unset, every night asks, as before.
  ([#95])

### Changed

- **`M` merges where the branch asks for no review.** A branch whose
  rules ask for no approving review reports no review decision, and `M`
  refused every PR on it as not approved. `M` now goes by GitHub's merge
  state there, and its question says `nobody has approved this`. It
  stops when a reviewer asked for changes, when GitHub blocks the merge,
  and while GitHub has not worked out whether the PR can merge; the key
  bar offers it exactly when it would work. A PR that waits on a review
  is refused as before. ([#92], [#93])
- **The promote steps ask for a person, not an approver.** `P` (open the
  promotion PR, merge it, tag go or hold) refuses a `[bots]` login and no
  longer asks `approvers_team`: those steps are below production, where
  the branch rules decide. ([#92])
- **Enter on a stage row** names what merged since the cut when a release
  is open; without one it says, as before, that the row is a branch.
  ([#94])

[#92]: https://github.com/solcyber/gh-dillodash/pull/92
[#93]: https://github.com/solcyber/gh-dillodash/pull/93
[#94]: https://github.com/solcyber/gh-dillodash/pull/94
[#95]: https://github.com/solcyber/gh-dillodash/pull/95

## [2.3.0] — 2026-11-17

**Polish.** The 2.1 and 2.2 speed-ups made safe, the key bar offers only
what works, confirms say what will happen, every message names a real
key, and the room no longer paints over the dashboard. Found by walking
every view of the demo at four sizes and by reviewing the parallel
refresh and the instant open.

### Fixed

- **A panic in one workflow no longer ends the program.** Since the
  refresh went parallel, each workflow's read ran out of reach of the
  refresh's recover. Now a workflow that panics fails alone: its last
  rows stay, and a warning names it. Any error other than a rate limit is
  a warning, so it can't hide another workflow's rate limit.
- **A rate limit right after the first list paints lands the rest.** CI or
  the fortress meeting the limit no longer fails the whole first load and
  leaves every key saying "still reading the workflows" for the back-off.
  A first load that fails anyway says why the keys wait, and that `r`
  tries again.
- **An open never shows a read from before a write.** A read-ahead that
  set off before you merged from the list could answer the open after it,
  showing the PR as open again with its keys live.
- **The read a write sets off is kept**, so the next open is whole at once.
- **A cancelled approve can't stand in for a later post's head check.**
- **The window strip on a night the clocks change** ends at the right
  hour.
- **A read shared within a refresh** no longer fails every reader when
  the first one is cancelled.
- **Promote: back-merges made through a side branch are not listed**
  (#80). A PR whose own commits carry a later tier's merge commit, and
  bring nothing else of their own, is a back-merge. That is proven with
  ancestry, so a branch cut from production or one that merged staging
  in stays listed. Optional `backmerge_title` covers cherry-picked
  back-merges. A `go` unit behind a back-merge says `after back-merge #N`.
- **Every message names the key as it is since 2.0.** The all-clear said
  `A` shows approved PRs (it's `s`), a landed release said "a on its row",
  and menus said "re-run 'a'". The same goes for the README, the example
  config that `config init` writes, and the update hint. Keys named in
  messages now come from one table, and a test fails on a retired letter.
- **The room's window bars never cover a letter.** They run in the
  blankest column and row near the middle of the glass, and break around
  text.
- **`config pull --force OWNER/REPO`** switches repos (the repo was
  dropped when it came after the flags), and every subcommand refuses a
  word it doesn't take.

### Changed

- **The key bar offers only what works on the selection.** No `A release
  NOW` on a release already on its way. No `D` once every deploy on the
  merge finished. On the stage row and on waiting runs, `o` opens the
  compare or the run, instead of an Enter that only refused.
- **Confirms say what happens.**
  - A waiting run's deploy approval names the run as its row does (`#412`)
    and what it ships (`main @3f888d2 — …`).
  - A terraform `/approve` that applies at once says "Applies at once:"
    and what.
  - A confirm keeps the row it asks about in view.
- **The status line:**
  - "press D on its row" is a next step in its own color, not a warning,
    and `r` doesn't replace it.
  - A plain "cancelled" is said plainly.
- **The header** keeps the clock, refresh and budget before the running
  version. A build from source shows as `+dev`.
- **The summary row:**
  - Counts of nothing are left out.
  - Whole items are dropped with a `…`, never cut.
  - Under a filter it shows the filter's own count.
- **Section headers:** a section without releases is "staging", and one
  with nothing queued is "the maintenance window".
- **The detail's position** reads `all 10`, or how far down the screen
  reaches (`L35–54/54 end`).
- **`--icons ascii`** draws no `·` or `—`, and section names line up.
- **The help** wraps at words on a narrow screen.
- **`version`** prints the commit, the Go version and the platform.
  **`config check`** ends with `config check: OK (…)`.

### Added

- `[workflows.promote] backmerge_title`.
- `internal/keymap`: the keys messages name, bound by the key table.
- The help lists exit statuses.

## [2.2.0] — 2026-11-14

**Snappy.** The keys never wait on GitHub to say they were heard. Measured
on one real configuration: opening a PR showed a spinner for 0.6–1.2 s and
dropped every key meanwhile; it now paints on the next frame, and complete
when the cursor rested on the row first. The check before an approval
posts took 0.6–0.9 s after the `y`; it now reads only the head (0.2–0.4 s)
while the question is still on screen.

### Changed

- **Enter opens at once.** The detail switches on the keypress: to a read
  kept from a moment ago when it is as new as the list row, else to the
  list's copy with the description and timeline marked as reading, while
  the full read runs beside the UI. Keys that act wait for it (`still
  reading #N`), so nothing posts on half the picture; looking, scrolling
  and Esc work meanwhile, never "busy". A kept read older than 15 s shows
  whole while it is read again, and keys that act wait for that read too;
  any write forgets every kept read. A read that lands after Esc or
  another open is kept, never shown.
- **Every answer is acknowledged on the same frame.** A `y`, a pick or a
  prompt answered while an action runs puts a spinner on the status line
  at once, and every write says what it is sending (`approving #N…`,
  `merging #N…`, `posting /approve on #N…`, `telling the manifest repo…`)
  before its round trip. The status spinner turns at its own pace instead
  of the idle loop's.
- **The head check reads while you read the confirm.** It asks only for
  the head commit. Before a review approval (pinned to the commit shown)
  it starts when the question opens, and a read older than 5 s by the
  answer is taken again; before an unpinned command (`/approve`,
  release-now) it still reads after the answer. The approvers-team check is read ahead
  the same way where it runs after a confirm.
- **Writes show on the spot.** A merge flips the list row to `merged`;
  labels, assignees and an issue's state change on the list as well as the
  detail; a posted comment appears in the timeline when the post returns.
  A refresh already in flight when the write went out can no longer put
  the old state back for a few seconds. After an approval, a merge or a
  comment the open detail alone is read again, so reviews and the timeline
  settle in one round trip instead of with the next whole refresh.

### Added

- **Read-ahead.** Resting the cursor on a row for a quarter second reads
  its detail ahead (one read at a time, never while rate-limited); an open
  while that read is out takes its answer instead of asking twice. The
  last 32 reads are kept.
- A render benchmark (`go test -bench BenchmarkView ./internal/ui`): one
  frame of the list, the detail or the help takes 0.5–3 ms at 120x40 and
  240x70, well inside the 33 ms frame.

## [2.1.0] — 2026-11-11

**A faster refresh.** Measured on one real configuration (five workflows,
five repos), a refresh that took 70 s cold and 39 s warm now takes about
10 s and 6 s, and the first list shows in about 3 s.

### Changed

- **Reads run side by side.** The list, your review requests and the open
  first-tier PRs are read at once. Workflows that read their own repos
  (promote, releases) start beside the list; the others run together once
  it lands. Inside each workflow, repos and their reads run at once. A
  client-wide cap of eight requests in flight keeps GitHub's secondary
  limits happy, and the first rate limit still stops the rest.
- **Promote's searches are four requests, not one.** GitHub answers four
  aliased searches about as slowly as four in a row, so each search is
  its own request, 100 results a page instead of 50. The ancestry checks
  that place whole-tier promotions are fetched together.
- **The first load shows the list first.** The PRs and issues appear as
  soon as they are read; workflow sections and CI follow. Until they land,
  a key that acts says "still reading the workflows" instead of acting
  without them.

### Added

- **Reads shared within a refresh.** Two workflows reading the same
  compare or tags cost one request.
- **Conditional requests.** REST reads send the last ETag; an unchanged
  answer (304) is served from memory and costs no rate limit.

## [2.0.0] — 2026-11-09

**Shift acts, lowercase looks.** Every key that changes something is now a
capital and asks first; the key bar leads with what you can do to the
selected row. Plus a polish pass: approvals pinned to the commit you read,
plans trusted only from the plan bot, a pager that can't be hijacked, a
dozen crashes and wrong labels fixed, and support for working beside an AI
agent.

### Changed: the keys

The rule: a key that changes something (on GitHub, your install or your
config) is a capital and asks first; a lowercase key only moves, opens or
shows. The vim motions `G`, `N` and the fortress's `HJKL` are the only
capitals that just move.

| 1.x | 2.0 |
|---|---|
| `a` approve (list and detail) | `A` |
| `A` show PRs others approved | `s` |
| `c` / `C` comment | `C` (Enter on an empty line opens `$EDITOR`) |
| `t` tag someone | `T` |
| `s` assign (issues) | `S` |
| `p` promote | `P` |
| `P` pull config, `R` restart into an update | `U` |
| `w` the window's `/attend`, `/release`, `/window-cancel` | `W` |
| `W` the room | `w` |
| `x` runs: re-run, cancel, reject, read a log | `x` reads a log; `X` re-runs, cancels, rejects, or runs a listed workflow |
| `M` `D` `L` `Z` `H` | unchanged |

- **Moved keys tell you where they went.** An old key now does nothing
  but say where it went ("`a` is now `A`…"). It never does something else.
- **A one-time card.** The first start of 2.x on a machine shows the table
  above once.

### Added

- **A key bar that guides.**
  - The keys that act on the selected row or the open item come first, in
    gold, labelled with what they will do there: `A release NOW`,
    `A /approve plan-set`, `P open the promotion PR`, `D approve deploys`,
    `U restart into v2.0.0`.
  - A key that does not apply to the row is not offered. The looking keys
    follow after a rule.
  - When nothing is being reported, the status line says what the row is
    waiting on and which key moves it on:
    `→ ops#8 awaiting review — A /approve plan-set · H to Ada · C comment`.
  - The help states the rule and shows acting keys in gold.
- **Working with an AI agent** ([docs](docs/agents.md)).
  - `[agent] name` names the agent in `H`'s question, the bar and its rows.
  - `[agent] login` draws its PRs, comments and reviews as the agent's
    work, by name, not as a bot's noise.
  - `[agent] section` gathers its open PRs, and the items handed to it,
    under its name. Its PRs still count toward "need you".
  - `--demo-agent` replays it offline: a repo that applies on approval,
    with a plan-set and a ceremony; a legacy repo whose merges apply;
    strict approvers.
- **`[reviews] merge_applies`.** In a repo whose merges deploy, `M` opens
  its question with "MERGING APPLIES", and the PR's header carries a chip.

### Fixed: what gets posted

- **An approval lands on the commit you read.** The review is pinned to
  the head that was on screen (`commit_id`). Every approve path re-reads
  the head before posting and refuses when it moved while the question
  was up.
- **Plans come from the plan bot only.** Plan digests, plan-set trailers
  and window verdicts are read only from `digest_bot`. A quoted digest or
  a pasted trailer can no longer become the plan-id `A` offers.
- **A head with no plan run has no live plan.** When the head's runs were
  read and none is the plan workflow, every digest on the PR planned an
  older head.
- **"NOT posted" is only said when it is true.** A command post that
  times out or gets a 5xx re-reads the thread. When the comment is there,
  it counts as posted. When the thread can't be read, the status line
  says "may have posted" and refreshes, instead of inviting a second
  `/approve` or `/release-now`.
- **The confirms are explicit.** `Z` asks y/N after its close-reason
  pick. Comments and merges name who they post as.

### Fixed: what the rows say

- **Deploys.**
  - A deploy that waited a night for its approval reads running, not
    "stuck? 9h": stuck now means no change for the threshold.
  - A failed lint or code-scanning run on the merge commit no longer
    turns a running release into a failed one.
- **The window.**
  - A manifest still open after midnight is last night's, not tonight's.
  - Each night is labelled with the zone in force on its date (EST/EDT).
- **Releases.** The release query reads 50 open PRs into production per
  repo and says how many it did not list.
- **Promote.** A first-tier change that reached production as a
  cherry-picked hotfix (a production PR naming it) counts as released. It
  no longer stays listed on the first tier until the lookback runs out.

### Fixed: crashes, hangs and lost work

- A file name ending in a wide character no longer crashes the files view
  on a narrow terminal.
- A pick menu no longer hangs on a pane one column wide.
- A panic in an action is an error on the status line. It no longer kills
  the process with the terminal left in raw mode.
- `D` during a refresh, and a posted window command, no longer write state
  the screen is drawing (a possible crash).

### Fixed: the screen and the pager

- **The pager is safe.** A PR's diff and a CI job's log reach `$PAGER`
  with colour kept and every other escape removed (clipboard writes,
  hyperlinks, screen clears, resets). A bare carriage return becomes a
  newline, so a line can't be overwritten.
- **Text and markdown.** An escape in a title is measured as it is drawn.
  A code fence closes only on a fence at least as long as the one that
  opened it.
- **Fortress mode.**
  - On 16 colours, dark gray is visible.
  - An item 0.3 days old stands on today's street in every city.
  - Times use the dashboard's zone.
  - The map rebuilds on every refresh.
  - Inside the release window's room on a mid-size terminal, the map
    takes the whole screen.
- **Smaller fixes.** The small Amos keeps his feet. The plans card's name
  column grows with the width.

### Fixed: updates and config

- **Rollback.**
  - A second dashboard no longer overwrites the `.prev` a rollback needs.
  - `update --rollback` exits 1 when it rolled nothing back.
  - A rollback sticks: auto-update skips that release until a newer one
    is out.
- **Installs.**
  - `U` (formerly `R`) is offered only when the binary this process runs
    was replaced.
  - An install uses the release its check read.
  - The build attestation must come from the release workflow
    (`--signer-workflow`).
- **Config files.**
  - A pulled config you edited by hand is backed up before a pull
    replaces it.
  - A second backup never overwrites the first.
  - `config init`, `pull` and `migrate` write the file the dashboard
    loads.
  - The "config outdated" banner follows the config this process loaded.
  - Equal `reserved_from` and `reserved_to` is an error, not a whole-day
    reservation.

## [1.13.0] — 2026-11-06

Two epigraphs, and waiting runs you can tell apart.

### Added

- **A quote on the room's wall.** A framed page from E. M. Forster's *A
  Room with a View* hangs in the room ("The Signora had no business to do
  it…"). It goes under the clock, below the plaque, or over the plant,
  wherever the wall holds the whole page. When nothing does, the page is
  left off rather than cut. The line-art room gets it as a ruled box, in
  plain ASCII with `icons = "ascii"`.
- **An epigraph over the fortress map.** Borges's "On Exactitude in
  Science" is laid over the map. It goes where it covers the fewest things
  and the least of the city. It never covers the look panel, the legend,
  the log, the edge counters or the cursor, and it moves away when the
  cursor comes near it. `b` toggles it, and `[display] fortress_epigraph`
  sets whether it starts on (default on). It is not drawn when the screen
  has no room for it.

### Changed

- **Waiting runs are identified on their rows.** The number column shows
  the run number (`#412`). The branch column shows what triggered the run:
  branch, short SHA, and the PR when the run came from one
  (`stage @9b1e4a7 (#230)`). `enter` shows the run's URL, and `:` matches
  the run number and id. Two runs of one workflow no longer look the same.

## [1.12.0] — 2026-11-06

A change can be followed and moved through every tier of a
branch-per-tier repo, not only the last hop. Waiting runs are read every
30 seconds, and a run that starts waiting on you is announced.

### Added

- **The `promote` workflow** (`[workflows.promote]`,
  [docs](docs/workflows/promote.md)). It is for repos with a first tier,
  a staging tier and production (`dev` → `stage` → `main`).
  - **The section.** A `promote` section has one row per change. It shows
    where the change is: `on dev`, `→ stage #N · ready` (or `checks`,
    `behind`, `conflicts`), `stage · untagged`, `stage · hold`,
    `stage · go`, or `stage · go · after #N` when a unit ahead of it holds
    the cut. It also shows what the change's tier deploy did: `dev ✓`,
    `stage deploying`, `stage waits · D`, or `stage ✗ <workflow>`.
  - **`p`** moves a change one tier on. On the first tier it opens the
    promotion PR: the change is applied to the staging head file by file,
    in one GitHub-signed commit. Any file the staging tier changed on its
    own makes it refuse. On an open promotion PR, `p` merges it once
    GitHub says it can. On a staging unit, it tags the unit `go/<N>` or
    `hold/<N>`.
  - **`D`** approves the deploy the change's tier waits on.
  - **The last hop** is still the release PR. The tag menu says which
    release PR carries the unit.
- **`first_tier_reviews = "open"`** lists every open, non-draft PR into a
  requested repo's first tier, whether or not a review was requested.
  GitHub Apps are left out. An agent's account counts, even when `[bots]`
  lists it.
- **`[workflows.waiting_runs] poll_secs`** (default 30, floor 10, `0`
  turns it off) reads the waiting runs between refreshes. The status
  line says once when a run starts waiting on an environment you can
  approve, including one that a team you're in reviews. `config check`
  prints the cadence and the promote line.

### Fixed

- A waiting run could be approved on GitHub before the dashboard listed
  it: with `refresh_secs = 300`, a run approved within five minutes
  never showed.

## [1.11.0] — 2026-11-06

An approval that will not merge by itself stays in view, a busy repo can
be listed for its review requests alone, and fortress mode gains the
Kowloon Walled City.

### Added

- **Stuck approvals.** An approved PR that will not merge by itself no
  longer drops off the list. My approval of an older commit (the head
  moved after it) or one that was dismissed reads `re-review`, counts as
  needing me, and the row says `stale: approved 1a2b3c4, head 5d6e7f8
  (+2)`. Someone else's stale approval, a conflict with the base, a
  failed check that blocks the merge, or a merge blocked by a rule reads
  `approved · stuck` with the reason; such a PR stays listed even while
  approved-by-others PRs are hidden. On my own PR a conflict or a red
  check counts as needing me. The detail repeats the reason.
- **`u` opens the changes since a stale approval**: the compare view from
  the approved commit to the head, so a re-approve is a look at the
  delta. The bar shows it while the selected PR's approval is stale.
- **`[reviews] requested_repos`**: busy repos listed only for the open
  PRs that ask for your review (directly or through a team), that you
  reviewed, or that you opened, with none of their issues or other
  traffic. A PR you approved stays listed, so a stale approval there
  comes back as `re-review`. `config check` counts them.
- **A third city for fortress mode: the Kowloon Walled City**, as it
  stood until 1993. Inside the walls a row is a metre and a day: the
  south wall is today, older work climbs north, and past the north wall
  (105 days) lies Lion Rock. Queued work sleeps in Kowloon City along
  Carpenter Road, releases wait at Kai Tak and leave down its runway into
  Kowloon Bay, and the look cursor finds the Yamen in the middle. `d`
  picks one of the three at random; `c` walks to the next.
- Release rows: my stale approval reads `needs approval` again, and
  someone else's reads `approved by <login> · stale`.

### Fixed

- `a` no longer refuses a re-approval with "already approved by you"
  after the head moved: an approval counts only for the commit it was
  given on.
- `M` in the detail refuses a PR GitHub says cannot merge (a conflict, a
  blocked merge): the detail query now reads the merge state the check
  needs, which it had silently skipped.
- List rows carry their base branch, so a `release/*` or `hotfix/*` head
  into a branch other than production is no longer taken for a release.
- The screenshot tool bounds each 24-bit colour channel when it paints.

## [1.10.0] — 2026-11-05

Issue triage from the detail view, a hand-off to an agent, and a
dashboard that can be held to the repos and the team it is for.

### Added

- **Triage keys** in the detail view. `L` adds one of the repo's labels or
  removes one the item carries (the menu marks them `[x]`). On an issue,
  `s` assigns a repo user or unassigns an assignee, and `Z` closes it as
  completed or as not planned, or reopens it after a confirm. The detail
  updates at once; the next refresh brings GitHub's word.
- **`H` hands the open PR or issue to an agent**: it adds `[agent]
  handoff_label` and, when `handoff_comment` is set, posts it, after a
  confirm. An agent that is a GitHub App's bot cannot be @-mentioned into
  a notification, so it watches the label. The bar shows `H` only while a
  label is configured.
- **`[github] allowed_repos`**: the only repos dillodash writes to. Every
  comment, review, merge, command, label, assignment, close or reopen,
  deployment approval or rejection, re-run, cancel and dispatch to any
  other repo is refused before a prompt, and again in the GitHub client
  underneath, so no key goes around it, including an item opened with `:`.
  Reading is unaffected. A test fails when a new write is added to the
  client without the guard. A workflow configured to write to a repo
  outside the list (`terraform_approve`, `waiting_runs`, a
  `[[workflows.dispatch]]`, ...) is a warning at load and in `config check`.
- **`[github] approvers_team_strict = true`** refuses a command a bot
  accepts only from an approver when the team cannot be read (a token
  without the organization's Members read, or a failed check), instead of
  warning and posting unchecked.
- **`[display] profile`**: a short badge in the header, for someone who
  runs more than one config.
- `config check` prints `writes: only to ...` when `allowed_repos` is set,
  and says strict mode refuses while the team cannot be read.
- `terraform_approve` reads `Window: **n/a (apply on approval)**` (or
  `**n/a**`) from a repo with no maintenance window: never disruptive, a
  plain `/approve`, the same as a digest with no Window line.

### Fixed

- **Waiting runs on the branch tip are listed.** A `workflow_dispatch`,
  `repository_dispatch` or `schedule` run from the production branch has
  the tip as its head, usually the last merged PR's merge commit, and the
  waiting approvals section left it out as if it were that PR's deploy,
  so a hand-dispatched gated run showed nowhere (#48). Only a `push` run
  on the merge commit of a PR listed in the same repo is left out now.
- **`digest_bot` and `conductor_bot` match exactly.** They matched by
  prefix, so a configured `deploy` also trusted a login `deploy-er`: its
  queue markers, refusals and release outcomes. They now match the login
  or its `[bot]` App form, case-insensitive, like `[bots] logins`.
- **The gallery is reproducible.** The day shots ran on the wall clock
  (the header clock, every age, which night is next) and the spinner on
  the process's age, so every regeneration rewrote every picture. They are
  drawn at a fixed instant now, and a snapshot's spinner turns with its
  clock; a test renders a shot twice and compares.

## [1.9.0] — 2026-11-05

A room to watch the release window from, a far louder launch, and a
release rail that only believes the release job.

### Added

- **The room.** During the release window the dashboard shrinks into a
  window at the middle of the screen, crossed by its mullions, and the
  rest of the screen is the room you watch it from: lamp-lit wall,
  curtains, plants, a portrait of Amos, a landscape, a wall clock with the
  real time, a mug steaming on the sill. Everything still works through
  the glass. `W` (it is on the plaque under the window) goes back to the
  normal dashboard, and brings the room back; each window starts in the
  room, as a reminder. Outside the window the dashboard stays plain and
  `W` steps into the room any time; the bar offers `W` whenever the room
  fits and is not shown. `[display] room = false` keeps the window plain
  too. The room needs 100x30; a
  smaller terminal gets the normal dashboard. With motion off the room
  holds still.
- **The launch, psychedelic.** From 256 colors up a release lands in a
  kaleidoscope plasma tunnel, with a rainbow rocket on a wiggle, smoke
  rings, a ripple shockwave, spiral-galaxy fireworks, a melting rainbow
  RELEASED! and Amos tumbling through. It runs 8 s; any key still ends it.
  Every color it paints keeps one lightness, so it flows and never
  flashes: a test plays every frame and holds it to the general-flash
  limit (no more than three opposing luminance swings a second over a
  large area). 16 colors and ASCII keep the classic launch.

### Changed

- `:` go to # searches every listed row, release rows included, and asks
  which repo when more than one lists that number. `repo#N` still works.
- A key pressed while an action is still running says so, instead of
  vanishing.

### Fixed

- An outcome comment (`## Released`, `## Failed`, ...) counts only when
  it is the release job's: posted by a bot, with a `Run:` line naming a
  run of the manifest repo. Anyone else's is shown as not believed. A
  release whose ending is known only from a label or a comment draws just
  the outcome, not phases nobody saw run.
- A `/release-now` whose dispatch failed reads `not told · M` in gold,
  with no spinner and no running clock, instead of looking in flight.
  After `M` it reads `merged by hand`.
- `D` in a detail view that was open across the merge re-reads the PR and
  finds the waiting deployment, instead of doing nothing; a failed read
  says why.

## [1.8.0] — 2026-11-04

The whole release night from the dashboard: review choices, runs,
dispatches and the window's newer rules. Plus the graphics pass and a
keyed hygiene check.

### Added

- `a` on a release offers **request changes**, with a reason: it takes the
  release out of the window. On a release you approved it also offers
  **dismiss my approval**; `a` again re-queues it. Both come after the
  existing entries, so enter and the numbers do what they did.
- A `/release-now` that no run picked up (its dispatch failed, or it was
  posted from the PR page) gets the dispatch for that same comment from
  `a` after two minutes: no second comment, no review.
- `x` acts on the runs of the selected row or the open PR (a release's run,
  a waiting run, the runs on its commit): re-run the failed jobs or every
  job, cancel, reject the deployment it waits on (its own confirm), or read
  a job's log in `$PAGER`. `D` still only approves.
- `X` runs a workflow the config lists under `[[workflows.dispatch]]`
  (`workflow_dispatch` on a file, or a `repository_dispatch` event): typed
  inputs, the exact request in the confirm, then the status line follows
  the new run. Nothing unlisted is ever dispatched.
- `[merge] methods` sets `M`'s merge method per repo.
- `maintenance_window` `reserved_from`, `reserved_to` and `reserved_stacks`:
  inside that span, `a` on a harmless plan to a reserved stack offers to
  wait, or to apply with the outside-window flag and a reason.
- A config installed with `config pull` is compared with its source about
  once an hour; when the repo has a newer one the status line says so, and
  `P` pulls it and restarts into it, keeping your place.
- **Missed freeze.** A night whose freeze never ran (the conductor's
  `missed_freeze_marker` comment, or a manifest still open
  `missed_freeze_grace_mins` after the cutoff) shows `missed freeze` and
  `missed_freeze_hint`; `w` offers no `/attend` or `/release` there.
- **Re-cut after the freeze.** A release whose head moved since the freeze
  recorded it reads `rolled · re-cut` instead of `scheduled`.
- `manifest_title` takes `{hhmm}`, and any `HH:MM` in it matches any time,
  so a night opened under an earlier start time is still found.
- `late_skip` and `closer`: the night line says `closes at …`, then
  `closer late`.
- The hygiene check is keyed: `internal/hygiene/denylist.txt` holds
  HMAC-SHA256 hashes under `DILLODASH_HYGIENE_KEY`, `cmd/gen-denylist`
  regenerates it from a list kept outside the repository, and `cmd/scan`
  checks PR titles, bodies, branch names and commit messages in CI. It
  also reads PNG text chunks and PDF text, phrases and short whole words,
  and reports every hit.
- `cmd/screenshot -tier 256|16|mono` draws a shot at that color depth; new
  shots `tier-16-night` and `tier-mono-list`.

### Changed

- The default window is a labelled example in UTC; set your own times.
- Both demos follow the configured window, and the release-night demo is a
  made-up night.
- The stuck-run line on a release card points at `x` instead of the
  Actions page.
- The legacy migration messages say "legacy config.ini".
- Release chips keep one meaning each: `✓ released` (pale blue) and
  `merged` no longer share the approved chip; `scheduled` sits on steel;
  what you act on now (`deploy waiting · D`, `bumped — a: release NOW`,
  `missed freeze`) is bold gold; a failure (`✗ release FAILED`, `✗ release
  refused`) is a darker gold.
- A release's rail is drawn per run phase: a pip per phase on its row
  (done blue, running gold, a line to come, a gold block where it failed),
  and a stepper of one segment per phase on its card, lined up with the
  steps.
- The release card fits every step at 24 rows: Amos walks the rail from 32
  rows, the rule line follows the steps while a release is in flight, the
  `T+` clock is bold and the apply budget counts down beside it.
- A night's manifest row draws the night's timeline in its title's place:
  the window as a rule, a mark per slot, a gold now mark while it is open.
- The night countdown is blue, gold in its last quarter hour, `live now`
  once the window opens, and stays on a narrow screen.
- Menus, the help and the message box dim the screen behind them; a y/N
  question sits under a gold rule.
- The summary row drops its zero counts first on a narrow screen and ends
  in an ellipsis; stage rows show go/hold/untagged as small chips.
- At 16 colors a gray chip is black on light gray and keeps its caps.
- A short screen's splash shows the small Amos in color; the help shows
  keys in blue.

### Fixed

- The message after approving deployments says what dillodash does next,
  instead of stopping mid-sentence.

## [1.7.1] — 2026-11-04

### Fixed

- `D` in a pull request's detail finds the deployments waiting on a PR
  that someone else merged (a release job, a teammate) while the detail
  was open. The detail query now reads the merge commit, so a refresh no
  longer drops it. Before, `D` said `not merged` while `M` said `already
  merged, press D`. A merged PR whose answer still lacks the commit
  re-reads it instead of pointing at `M`, and an open detail falls back
  to its listed row's merge commit.

## [1.7.0] — 2026-11-03

A clock on the header row.

### Added

- The header shows the time in UTC and in a second zone:
  `2026-11-03 04:12:33.45 UTC  23:12:33.45 EST`. The second zone is New
  York by default, labelled `EST` or `EDT` by the season; `[display]
  clock_timezone` changes it (any IANA zone), `clock_tz_label` relabels it
  (`ET`), and `clock = false` hides the clock. Hundredths redraw at about
  30 frames a second; with `motion = "off"` the clock shows whole seconds
  and the dashboard wakes once a second instead.

### Changed

- The header keeps the acting login (`as alice`) ahead of the clock, the
  refresh time and the meters: a narrow terminal drops those first. Only
  the version outranks the login.

## [1.6.1] — 2026-11-02

Polish after 1.6.0: a release night's slots show from the first refresh,
the restart-first prompt 1.6.0 promised, and release rows that keep what
matters on a narrow screen.

### Fixed

- With releases on, the maintenance window reads the manifests from the
  first refresh (and after `R`), so tonight's slots and `w` no longer wait
  up to a refresh interval; a release that joins the queue mid-session
  pulls the next refresh in.
- `a`, `M`, `D` and `w` with a newer release installed ask `restart into
  vX first?` (1.6.0's notes promised it; the build asked only whether to
  go on): yes restarts in place, keeping the view and the open PR; no goes
  on with this build.
- Release rows size the number column by the `#N` they print, not
  `repo#N`, so their author and age stay; at 80 columns a release keeps
  its phase chip (slot, rail, `bumped · a: NOW`) and its branch title is
  clipped instead.
- `dillodash update` that can replace no install (a pinned extension,
  launchers only) says so and exits 1 instead of succeeding silently; its
  errors name the next step, and the notes excerpt stops at the first
  section instead of cutting a list item.
- The help legend fits its box and shows the bumped chip; the release
  help and the release card say `M` is the last resort, not the way a
  release merges at its slot.
- Overlays blank a cell either side, so the list's selection bar no
  longer shows against the help border.
- Countdowns under an hour read `starts in 4m`, not `0h04m`.

### Added

- `config check` prints `auto-update: on|off`, and what turned it off
  (`DILLODASH_AUTO_UPDATE` or `[update] auto`).
- `docs/keys.md` lists `a` on a release row and `y` outside the list.

### Changed

- `--demo` and `--demo-night` together are refused; `config init` on an
  existing file names the next step.
- No `env_followup` setting: `D` on a release row already approves
  whichever environment its deploy waits on, and the row names it.

## [1.6.0] — 2026-11-02

A release night in dillodash alone, and installs that keep themselves
current: release NOW from every place a release can be opened (#23), a
warning on a stale build (#22), the identity check, lane and slot cancel
of a manual night (#24), and a verified auto-update with `R` to restart
into it (#25).

### Fixed

- `a` on a release offers release NOW from every place a release can be
  opened, and never the core's "already approved by you for this head —
  a second review changes nothing" (#23). 1.5.3 let `a` reach the release
  workflow, but the workflow still let go of a release whose row did not
  carry its info: one opened with `:`, one whose state had not loaded, or
  one whose state a rate-limited refresh had dropped. Now:
  - With no row to go by, a PR open into `production_branch` of an
    enrolled repo from a `release_prefix` or `hotfix_prefix` head is a
    release. Before the enrolled repos are known, `a` says `couldn't read
    release state for <repo>#<n> yet — press r and retry` and posts
    nothing.
  - A release PR goes to the release workflow before the plan workflow,
    so a release whose thread quotes a plan digest is no longer answered
    as a plan.
  - A refresh that stops at a rate limit before the release workflow
    keeps the releases section instead of blanking it until the next
    clean refresh.
  - `M` on a release reads the same release state `a` does; before, it
    only looked at the row's own info.
- `:` reaches the enrolled release repos, not only the review repos.

- After release NOW on a release the window bumped or rolled, its row
  follows the command (dispatched, then the run) instead of staying
  `bumped` (#24).
- A message a workflow gives while a refresh is applied (a release
  landed, or FAILED) is no longer replaced by `refreshed at …` or cleared
  by the same refresh (#24).
- A merged release whose deploy waits on an environment names it:
  `merged; its deploy waits on stg — press D on its row` (#24).
- `M` on a release outside the window points at `a` while the release-now
  dispatch can fire: merging by hand is the last resort, for when the
  dispatch failed this session, the command has waited five minutes
  with no run (a restart forgets a failed dispatch), or
  `release_now_dispatch` is off (#24).

### Added

- A release the freeze bumped (the manifest item's `bumped` flag) ends
  its rail as `bumped` instead of being read as an unknown status. A
  bumped or rolled release you approved says `bumped — a: release NOW`
  on its chip, and its card's `a:` line says that NOW posts the command
  with no second review (#23).
- A stale build says so. At startup dillodash reads the latest release
  (a conditional request, cached in `~/.cache/dillodash`, quiet when
  offline); when it is newer than the running build, the header's
  version turns gold (`v1.5.2 → v1.5.4`) and the status line says
  `dillodash v1.5.2 — v1.5.4 is out: gh extension upgrade dillodash` on
  every screen (a standalone binary gets its own line). `a`, `M`, `D`
  and `w` first name what the build lacks — `release NOW on an approved
  release needs ≥ v1.5.3 — you run v1.5.2: …` — and ask before going on
  with it, instead of a generic answer that hides the missing fix (#22).
- `config check` reports the running version against the latest
  release, and lists every dillodash on the machine with its version:
  the gh extension, each `dillodash` or `gh-dillodash` on `PATH`, a
  launcher script as a launcher (never asked its version), and installs
  of different versions are named (#22).
- For workflow authors: `workflow.App.StaleFor(action)` and
  `workflow.StaleGate(app, action)` (#22).
- A manual release night in dillodash alone (#24):
  - **Identity before posting.** `[github] approvers_team = "org/team"`:
    before the review that queues a release, `/release-now`, `/attend`,
    `/release`, `/window-cancel` or `/approve`, dillodash checks the
    posting login is an active member and refuses otherwise, naming the
    login and, when the token came from `GH_TOKEN` or `GITHUB_TOKEN`, the
    variable. A bot login is refused with or without a team. When the
    token cannot read the team, it warns and posts. `config check` reports
    the membership. The token needs the organization's Members read for
    the check.
  - **`a` on a release row** in the list, without opening it first.
  - **The lane.** `[workflows.release_pr] lane_order`: when a release in
    the lane lands, its message names the next approved one (`next in
    lane: <repo>#<n> — a on its row: release NOW`); NOW on a release
    while another in the lane is still on its way asks first.
  - **A slot on the manifest.** release NOW on a release that holds a
    slot on a manifest offers `/window-cancel rel:<repo>#<n>` in the same
    flow (y/N).
  - **The countdown.** `[workflows.release_pr] apply_budget_mins`: a
    release in flight counts down on its row (`23m left`, `over by 4m`).
  - **`--demo-night`** replays the night offline, on its own clock (it
    starts at 22:55 ET on a window night whenever it is run): a bumped release out
    with release NOW, the next in the lane with its slot cancelled, its
    migration's `stg` and `prod` approved with `D`. The gallery has a shot
    of each step, and the release-pr doc a section on the night.
- dillodash keeps itself on the latest release (#25). A running
  dashboard checks at startup and every 30 minutes (conditional on the
  ETag); a newer release is downloaded in the background and installed
  only when its SHA-256 matches the release's `digest` **and** `gh
  attestation verify --repo solcyber/gh-dillodash` passes. It goes over
  every install dillodash may replace — the gh extension (its
  `manifest.yml` tag follows) and standalone binaries — by a rename
  beside each, the old binary kept as `<name>.prev`. A launcher script, a
  pinned extension and a path dillodash cannot write are left alone, the
  last with the one command that would update it. A refusal replaces
  nothing and stays on the status line, marked as an error. Never a
  downgrade, a draft or a prerelease.
- `R` restarts into the installed release on the same view: the open PR
  or issue, the selected row and the filter come back. It waits for an
  action in flight. Until then `a`, `M`, `D` and `w` offer the restart
  first (#25).
- `gh dillodash update` installs the latest release now and prints what
  changed; `gh dillodash update --rollback` swaps the `.prev` binaries
  back (#25).
- `[update]` with `auto` (default `true`; `false` keeps the check and
  the banner and installs nothing) and `channel` (`stable`), and
  `DILLODASH_AUTO_UPDATE=0` to pin one host whatever a pulled config
  says (#25).

## [1.5.4] — 2026-10-30

### Fixed

- `w` offers `/window-cancel rel:<repo>#<n>` on a release. A release
  queued by its approval never carries the queued label (the conductor
  labels it scheduled at the freeze), so the cancel entry was missing for
  every release, from its row under the night and from its detail view.
  Before the freeze the manifest does not list a release yet, and the
  conductor refuses a cancel for it, so the entry is marked `(not now)`
  and says a Request changes review takes it out instead (#20).
- A release merged with its deploy held at a required-reviewer
  environment no longer ends as *lost track* after 90 minutes. The
  outcome heading `## Release merged; the deploy is WAITING on an
  environment approval`, the label `window:pending` and the manifest
  status `PENDING …` end it as **`deploy waiting · D`** in gold, with one
  notice naming the environment and a card line pointing at `D`. When
  someone swaps `window:pending` for `window:applied` (or
  `window:failed`) by hand, the row follows the label (#20).
- Docs: `auth.md` names Deployments write, not Actions write, for `D`;
  `maintenance-window.md` covers release rows, the release cancel, and
  that the conductor, not dillodash, checks the team; `release-pr.md`
  lists the exact outcome headings dillodash reads (#20).

### Added

- `pending_label` under `[workflows.maintenance_window]` (default
  `window:pending`).

## [1.5.3] — 2026-10-30

### Fixed

- `a` on a PR you already approved reaches its workflow instead of
  stopping at "already approved by you for this head". The core refused
  first, so a release approved earlier and then bumped from the window
  could not be released NOW from dillodash, and a queued terraform plan
  could not be re-approved with `--outside-window`: both had to be posted
  by hand. Now:
  - `release_pr`: an approved release offers only **release NOW**, which
    posts `/release-now "<reason>"` and fires the dispatch with no second
    review; one already on its way posts nothing.
  - `terraform_approve`: the `/approve` (with `--outside-window` when
    asked) is posted and the approving review is skipped, since yours
    stands; with no live plan, `a` says the PR is approved and posts
    nothing.
  - A PR no workflow takes keeps the refusal.
- For workflow authors: `workflow.IApproved(app, pr)` is the core's rule
  (approved with `a` this session for the current head, or your review on
  GitHub). A workflow's `Approve` now runs before that check, so one that
  submits a review must look it up itself.

## [1.5.2] — 2026-10-29

### Changed

- The Amos who walks the rail in a release's mission-control card is the
  splash's Amos, small and in his own colors, where the terminal can show
  the sprite; the ASCII glyphs, `mascot = "ascii"` and 16 colors keep the
  line art.

## [1.5.1] — 2026-10-29

### Added

- `--demo` carries two Actions runs waiting on an environment, so the
  `waiting approvals` section, its summary and `D` on a run are on screen.
  The gallery gains the section, `D` on a run, and fortress mode over
  Chicago next to Manhattan.

### Fixed

- The gallery's scripts are checked against what they draw: each shot
  names the text its frame must show, and the README's picture must open
  the release. A new fixture row used to shift the cursor-driven shots
  silently onto the wrong row. The fortress shot no longer flips a coin
  for its city on every render.

## [1.5.0] — 2026-10-29

### Added

- **`waiting_runs`, a fourth optional workflow.** Actions runs that wait
  on an environment approval with no listed PR behind them (a production
  deploy dispatched by hand, an ops workflow run from `main`) get a
  `waiting approvals` section: the workflow, its `run-name` title, the
  branch, who started it, its age and a chip per environment
  (`approve: prod` when you are a reviewer, `waits: prod` when someone
  else is), and `N runs waiting, M on you (D)` in the summary. `D` on a
  row approves the environments you review, with `approval_comment`; when
  none is yours it names who can (or that you dispatched it and the
  environment forbids self-review). A run on a listed merged PR's merge
  commit (a release's deploy) stays under that PR; a run on an open PR's
  head is listed, since `D` on an open PR does not approve. New table
  `[workflows.waiting_runs]` with `enabled`, `repos` (default: the review
  repos) and `approval_comment`; the token needs Actions read and, for
  `D`, Deployments read and write on those repos.
  See [docs/workflows/waiting-runs.md](docs/workflows/waiting-runs.md).
- For workflow authors: `workflow.RowDeployer` lets a workflow's own row
  answer `D` before the merged-PR path; `ghapi.Client` gained
  `RepoWaitingRuns`; `model.WorkflowRun` carries `HeadBranch` and `Actor`,
  `model.PendingDeployment` its `Reviewers`.

### Fixed

- `release_pr` live progress:
  - A `/release-now` posted again after an outcome comment is followed
    again. Before, the old outcome won and the new run was never looked for.
  - Each flight's outcome is announced, so a second failure toasts like
    the first. A release that finished, or was lost, before the dashboard
    started is drawn but not announced on every launch.
  - A finished release's T+ clock and "released … after X" stop at the
    finish. A lost one stops at the timeout.
  - A failed dispatch to the manifest repo says on the card that nothing
    will pick the release up on its own.
  - A manifest "run cancelled" reads *cancelled*, not *failed*.
  - The poll clears the last cycle's error. The card says what happens
    next instead of always "retrying".
  - A hotfix's `a` menu no longer offers a queue it never joins.
- A poll that read the world before a refresh landed no longer overwrites
  the refresh's newer data. A poll that fails or panics says so on the
  warn line instead of freezing the rail in silence.
- An open release in flight no longer re-renders its whole description and
  comment thread every frame: the markdown is kept while only the card
  moves.
- The release row's kind column is measured with the widest clock, so the
  columns no longer slide as the clock grows. A narrower list keeps a
  phase-only chip before it drops the column. The card's phase names line
  up and fit *waiting for slot*.
- Eight screenshots in `docs/workflows/` pointed at `docs/docs/shots/`.
  The gallery test now resolves every image from its doc.

### Changed

- `config check` says where `/release-now` is dispatched and whether
  releases are followed live, and probes the manifest repo for write and
  for its apply workflow's runs.
- Config: `progress_poll_secs` has a floor of 10 and `apply_workflow`
  must be a file name. Warnings for an `apply_run_match` without
  `{number}`, and for dispatch or live-progress keys set while the
  maintenance window is off.
- Each screenshot's caption lives in one place (`ui.ShotCaptions`), and
  every doc's alt text must match it. The demo's pull requests have
  descriptions of their own, and the unicode shot uses the app's own
  glyph setup.

## [1.4.1] — 2026-10-29

### Fixed

- With `approval_queues_for_window = true`, an approved release now shows
  under its night in the window section, the way the conductor sees it:
  the approving review is the queue signal and nothing is labelled before
  the freeze, so a release waited for a `window:queued` label that never
  comes. The rule is the conductor's: an open, non-draft `release/*` PR
  with an APPROVED review no older than three nights; a hotfix never
  queues; a release on its way (released NOW, or at its slot) is back
  among the releases with its rail. The release query now reads each
  review's `submittedAt` for the age.

## [1.4.0] — 2026-10-29

### Added

- **Live release progress.** A release sent on its way (`/release-now`, or
  the night's manifest) is followed to its outcome: the manifest repo's
  apply run step by step, the PR's outcome comment and labels, the window
  item's status and the app repo's deploy runs. The row shows a **rail**
  that fills phase by phase with the clock (`deploying 3/9 · 2m`), the
  detail a mission-control card (T+ clock, the rail with Amos on it, one
  row per phase with its clock and technical tail, the outcome, the run),
  and one message says how it ended, with the launch when it landed.
  Polling runs only while something is in flight, at most a few small
  calls per release every `progress_poll_secs`; the whole-dashboard
  refresh is untouched. New keys under `[workflows.release_pr]`:
  `apply_workflow`, `apply_run_match`, `progress_poll_secs`,
  `progress_timeout_secs`; under `[workflows.maintenance_window]`:
  `applied_label`, `failed_label`. `--demo` carries a release in flight.
- For workflow authors: `workflow.Poller` (a light poll between
  refreshes), `RowKind.Live` (a row that keeps the frame clock running),
  `ManifestItemProvider` and `ScheduledProvider`; `ghapi.Client` gained
  `WorkflowFileRuns` and `RunJobs`. The deploy watch still rides the full
  refresh; moving it onto the poller is a follow-up.
- `config check` prints the token's role in every review repo (`write:
  yes (ADMIN)`, `write: NO (READ)`), read from the list query at no extra
  cost, and fails when every review repo is read-only, so a wrong `gh`
  account or a read-only collaborator is caught before the first `a` hits
  a 403. The closing line now says what was probed and what was not
  (fine-grained grants, Actions write, protection rules). (#8)

## [1.3.0] — 2026-10-29

### Added

- `release_pr`: *release NOW* also tells the maintenance-window repo.
  After the review and the `/release-now "<reason>"` comment land, the
  dashboard fires a `repository_dispatch` on the window's `manifest_repo`
  (`release_now_dispatch`, default true; event
  `release_now_dispatch_event`, default `release-now`; payload
  `{repo, pr, comment_id}`), because a comment in the release repo never
  reaches the manifest repo's workflows on its own. The payload only names
  the comment; the receiver re-reads it. A failed dispatch after the
  comment landed is reported on the status line with a pointer at `M`.
  The token needs Contents write on the manifest repo for it (#11).
- `ghapi.Client` gained `PostComment` (the comment's id) and `Dispatch`.

### Fixed

- The release workflow's notes step matched the CHANGELOG heading
  `[X.Y.Z]` against the tag with its brackets, so it found no notes. It
  now strips the brackets first.

## [1.2.0] — 2026-10-29

A polish release: three filed issues, several latent bugs, and a pass
over every surface of the app, the command line and the docs.

### Fixed

- `release_pr` rows showed no CI with a fine-grained PAT: the release
  workflow read only the GraphQL check rollup, which such a token cannot
  see. Release PRs now go through the same Actions fallback as the review
  list, in one CI pass with one cache (#5).
- `config check` passed, and the dashboard would post, as a login listed
  in `[bots]`. Both refuse now, naming the token source to fix; a token
  from `GH_TOKEN` or `GITHUB_TOKEN` gets a note that it overrides the `gh`
  login, and `docs/auth.md` says so (#6).
- The detail heading of a PR from a repo other than the sole review repo
  read a bare `#N`; it always carries the repo now. The list key bar
  shows `D deploys` while `release_pr` is on, and the help lists `D`
  under the list (#7).
- Ctrl-C inside `$PAGER` or `$EDITOR` killed the dashboard once the child
  exited. Bubble Tea owns the signals during the TUI now; Ctrl-C on the
  dashboard itself quits (exit 130), `q` during an action warns once and
  quits on a second press.
- The release workflow re-annotated the previous refresh's rows on the
  refresh goroutine while the UI could be reading them (a concurrent map
  write); the rows are cloned first.
- One failing chunk of repos threw the whole refresh away; a chunk's
  error now lands as a warning on its repos and the rest show. A rate
  limit met by a workflow backs the refresh off like one met by the list.
- The Actions CI fallback switched itself off for a repo on any error,
  a timeout included, until restart; it now latches only on a permission
  refusal, keeps the last cluster through a transient failure, and `r`
  re-tries a latched repo.
- Secondary (abuse) rate limits without `Retry-After` were retried after
  15 s; they wait at least a minute now, and an HTTP-date `Retry-After`
  is parsed. A PR with more than fifty checks could show green while a
  check past the page failed; the rollup state covers the rest.
- `ci_recheck_secs`, `deploy_stuck_secs`, `deploy_refresh_secs` and
  `list_other_prs` were parsed and did nothing (or only changed a
  message); all four work.
- Pasting into the comment, filter or go-to prompt did nothing, and an
  IME commit or an emoji with a modifier was dropped; both insert now.
- `config init --help`, `config migrate --help` and `font install --help`
  acted instead of printing help; every subcommand has a real flag set.
- `config pull` silently replaced a hand-written config or switched the
  repo it followed; both need `--force` now, and the previous file is
  kept as `config.toml.bak`. Config writes are atomic.
- On Windows without `HOME`, `config init` wrote `.config` relative to
  the current directory; `USERPROFILE`, `%APPDATA%` and the OS home are
  honoured. The browser opens through `rundll32` instead of `cmd /c
  start`, which interpreted `&` in a branch name; refs in URLs are
  escaped.
- `[bots]` logins matched by prefix (a configured `al` made `alice` a
  bot); the match is exact, with or without `[bot]`.
- A second `a` on a PR you already approved posted a second review; Esc
  on the inline comment prompt said "empty"; `n` with no search said `no
  match for ""`; raw markdown mode and the scroll glide leaked from one
  PR to the next; a search followed you into the diff; the cursor jumped
  to the top when its row was filtered away.
- Below about fifty columns PR titles vanished and the help overlay lost
  its legend and hint on short terminals; file paths lost their base
  name; ages past two years overflowed the column; a search highlight
  shifted on text whose lower-casing changes its length (`İ`).
- `go test ./...` opened the test fixture's `acme` URLs in the
  developer's browser and overwrote their clipboard: the UI tests press
  `o` and `y`, which started the real `open` and `pbcopy`. The model
  reaches the browser and the clipboard through hooks the test harness
  scripts, and a test checks they stay scripted.

### Added

- `docs/keys.md` is generated from the key table the dashboard runs on,
  and tests keep the key bar, the help overlay, the doc and the workflow
  package's reserved keys in step.
- `e` shows the last status or error message in full; a line wider than
  the terminal ends in a visible ellipsis. The help overlay scrolls.
- `gh dillodash font license` prints the bundled font's licences, and
  `font install` writes them beside the font files.
- `:` accepts `owner/repo#N`, and refs read `owner/repo#N` when the
  configured repos span owners (two repos with the same name under
  different owners no longer share state).
- `GH_HOST` is honoured when `[github] host` is unset; `GH_EDITOR` and
  `GH_PAGER` win over `VISUAL`/`EDITOR` and `PAGER`; Windows falls back
  to `notepad` and `more`; the clipboard prefers a real tool and reports
  OSC 52 honestly.
- The dashboard refuses to draw into a pipe and points at `config check`.
- Release builds carry artifact attestations and run the test matrix
  first; CI runs the race detector, staticcheck, govulncheck and `go mod
  tidy -diff`.

### Changed

- Built with Go 1.27.3 (stdlib fixes for `net/http`, `crypto/tls`,
  `crypto/x509`); building from source needs Go 1.27.
- Status text follows one convention (lowercase, em dashes, keycap
  names); GitHub review states read `changes requested`; short SHAs are
  seven characters everywhere.
- Idle, the dashboard sleeps until the next second a countdown shows or
  the next refresh, instead of ticking 2.5 times a second.
- The maintenance window's `cutoff < release_from < start < end` is an
  error, not a warning.
- Doctor errors print once; a bad token exits 2 like every other refusal
  to start.

## [1.1.0] — 2026-10-28

- `gh dillodash config pull owner/repo[:path]` installs the config from a
  repository through the `gh` token, validates it first, and records its
  source; a bare `config pull` refreshes it and `config check` reports
  whether the installed copy is current.

## [1.0.0] — 2026-10-28

First public release of dillodash, a rewrite in Go of an internal Python
dashboard, as a GitHub CLI extension.

- Multi-repo review list with status chips, CI glyphs (with the Actions
  fallback for tokens that cannot read the check rollup), diffstat, author,
  age; open issues below.
- Detail view with rendered markdown, the review timeline, changed files,
  in-app diffs and `$PAGER`; approve, comment, tag, merge, approve
  deployments.
- TOML configuration, `config check`, `config init`, `config migrate` from
  the old INI format; `gh` authentication, GitHub Enterprise Server.
- Optional workflows: `terraform_approve`, `maintenance_window`,
  `release_pr`, each with its protocol documented.
- Fortress mode, the splash, wipes, confetti, the release launch, and Amos.
- The bundled Hack Nerd Font Mono and `font install`.

[2.23.0]: https://github.com/solcyber/gh-dillodash/compare/v2.22.0...v2.23.0
[2.22.0]: https://github.com/solcyber/gh-dillodash/compare/v2.21.0...v2.22.0
[2.21.0]: https://github.com/solcyber/gh-dillodash/compare/v2.20.0...v2.21.0
[2.20.0]: https://github.com/solcyber/gh-dillodash/compare/v2.19.0...v2.20.0
[2.19.0]: https://github.com/solcyber/gh-dillodash/compare/v2.18.0...v2.19.0
[2.18.0]: https://github.com/solcyber/gh-dillodash/compare/v2.17.3...v2.18.0
[2.17.3]: https://github.com/solcyber/gh-dillodash/compare/v2.17.2...v2.17.3
[2.17.2]: https://github.com/solcyber/gh-dillodash/compare/v2.17.1...v2.17.2
[2.17.1]: https://github.com/solcyber/gh-dillodash/compare/v2.17.0...v2.17.1
[2.17.0]: https://github.com/solcyber/gh-dillodash/compare/v2.16.0...v2.17.0
[2.16.0]: https://github.com/solcyber/gh-dillodash/compare/v2.15.0...v2.16.0
[2.15.0]: https://github.com/solcyber/gh-dillodash/compare/v2.14.0...v2.15.0
[2.14.0]: https://github.com/solcyber/gh-dillodash/compare/v2.13.0...v2.14.0
[2.13.0]: https://github.com/solcyber/gh-dillodash/compare/v2.12.0...v2.13.0
[2.12.0]: https://github.com/solcyber/gh-dillodash/compare/v2.11.1...v2.12.0
[2.11.1]: https://github.com/solcyber/gh-dillodash/compare/v2.11.0...v2.11.1
[2.11.0]: https://github.com/solcyber/gh-dillodash/compare/v2.10.0...v2.11.0
[2.10.0]: https://github.com/solcyber/gh-dillodash/compare/v2.9.0...v2.10.0
[2.9.0]: https://github.com/solcyber/gh-dillodash/compare/v2.8.0...v2.9.0
[2.8.0]: https://github.com/solcyber/gh-dillodash/compare/v2.7.0...v2.8.0
[2.7.0]: https://github.com/solcyber/gh-dillodash/compare/v2.6.0...v2.7.0
[2.6.0]: https://github.com/solcyber/gh-dillodash/compare/v2.5.0...v2.6.0
[2.5.0]: https://github.com/solcyber/gh-dillodash/compare/v2.4.0...v2.5.0
[2.4.0]: https://github.com/solcyber/gh-dillodash/compare/v2.3.0...v2.4.0
[2.3.0]: https://github.com/solcyber/gh-dillodash/compare/v2.2.0...v2.3.0
[2.2.0]: https://github.com/solcyber/gh-dillodash/compare/v2.1.0...v2.2.0
[2.1.0]: https://github.com/solcyber/gh-dillodash/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/solcyber/gh-dillodash/compare/v1.13.0...v2.0.0
[1.13.0]: https://github.com/solcyber/gh-dillodash/compare/v1.12.0...v1.13.0
[1.12.0]: https://github.com/solcyber/gh-dillodash/compare/v1.11.0...v1.12.0
[1.11.0]: https://github.com/solcyber/gh-dillodash/compare/v1.10.0...v1.11.0
[1.10.0]: https://github.com/solcyber/gh-dillodash/compare/v1.9.0...v1.10.0
[1.9.0]: https://github.com/solcyber/gh-dillodash/compare/v1.8.0...v1.9.0
[1.8.0]: https://github.com/solcyber/gh-dillodash/compare/v1.7.1...v1.8.0
[1.7.1]: https://github.com/solcyber/gh-dillodash/compare/v1.7.0...v1.7.1
[1.7.0]: https://github.com/solcyber/gh-dillodash/compare/v1.6.1...v1.7.0
[1.6.1]: https://github.com/solcyber/gh-dillodash/compare/v1.6.0...v1.6.1
[1.6.0]: https://github.com/solcyber/gh-dillodash/compare/v1.5.4...v1.6.0
[1.5.4]: https://github.com/solcyber/gh-dillodash/compare/v1.5.3...v1.5.4
[1.5.3]: https://github.com/solcyber/gh-dillodash/compare/v1.5.2...v1.5.3
[1.5.2]: https://github.com/solcyber/gh-dillodash/compare/v1.5.1...v1.5.2
[1.5.1]: https://github.com/solcyber/gh-dillodash/compare/v1.5.0...v1.5.1
[1.5.0]: https://github.com/solcyber/gh-dillodash/compare/v1.4.1...v1.5.0
[1.4.1]: https://github.com/solcyber/gh-dillodash/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/solcyber/gh-dillodash/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/solcyber/gh-dillodash/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/solcyber/gh-dillodash/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/solcyber/gh-dillodash/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/solcyber/gh-dillodash/releases/tag/v1.0.0
