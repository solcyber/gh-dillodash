# dillodash

A terminal dashboard for the pull requests that are waiting on you. Open one,
read it, approve it, comment, merge it, approve its deployments, and watch CI
without leaving the terminal. If your bots speak one of its protocols, it
also drives releases, plan approvals and maintenance windows. Runs as a
GitHub CLI extension, so it signs in the way `gh` does, and it works against
any GitHub organization, including GitHub Enterprise Server.

![The dillodash list: pull requests with status chips, CI glyphs, diffstat, author and age, issues below, and a pull request's detail view](docs/screenshot.png)

Amos the armadillo lives in the splash screen and keeps you company when the
list is empty.

## Install

Needs the GitHub CLI (`gh` 2.x; 2.49 or newer to verify updates). Any
terminal works: truecolor and 256 colors render the full palette, 16 colors
and `NO_COLOR` get their own ([docs/display.md](docs/display.md)). The
release binaries cover macOS, Linux, FreeBSD and Windows.

```sh
gh auth login                  # if you have not signed in to gh yet
gh extension install solcyber/gh-dillodash
gh dillodash font install      # the Nerd Font the default icons need; set it as the terminal's font
gh dillodash --demo            # try it on an offline fixture first, no GitHub needed
gh dillodash --demo-night      # replay a manual release night offline
gh dillodash --demo-agent      # replay a team working with an AI agent offline
```

The default icons need a Nerd Font; without one, pass `--icons unicode`
(or set `icons = "unicode"`, see [docs/fonts.md](docs/fonts.md)). Then:

```sh
gh dillodash config init       # writes a starter config and prints its path
$EDITOR <that file>
gh dillodash config check      # validates it and probes what your token can read
gh dillodash
```

`config init` never overwrites a config that is there; where it looks is
at the top of [docs/configuration.md](docs/configuration.md).

To build from source (Go 1.27.4 or newer):

```sh
git clone https://github.com/solcyber/gh-dillodash && cd gh-dillodash
go build                       # writes ./gh-dillodash
gh extension install .         # gh dillodash now runs this build
```

A source build reports `dev+<commit>` as its version and never updates
itself.

The smallest working config is two lines:

```toml
[reviews]
repos = ["acme/infra", "acme/web-portal"]
```

Everything else is optional and documented in [`config.example.toml`](config.example.toml).
An organization can keep its config in a repo and install it with
`gh dillodash config pull owner/repo` (see [docs/configuration.md](docs/configuration.md)).

dillodash keeps itself up to date: a newer release is downloaded in the
background, verified against its digest and its build attestation, and
installed beside the old one; `U` restarts into it where you were.
`gh dillodash update` does it now and `--rollback` undoes it;
`[update] auto = false` (or `DILLODASH_AUTO_UPDATE=0`, for one host under
an org's pulled config) only warns: the header turns the version gold,
`v2.14.0 → v2.15.0`, and `A`, `M`, `D`, `W` and `P` say what this build lacks
before they run. Once a newer release is installed, those keys offer the
restart first. `config check` lists every dillodash on the machine with
its version and says whether auto-update is on. Remove it with
`gh extension remove dillodash` (the config file and any installed font
stay until you delete them). When something looks
wrong, [docs/troubleshooting.md](docs/troubleshooting.md) lists the
symptoms.

## A tour

![A pull request's detail: the header, the description rendered from markdown, then comments and reviews in order](docs/shots/pr-detail.png)

![Mission control for a release in flight: the T+ clock, a rail of one segment per phase, one row per phase with its clock and its technical tail, the run](docs/shots/release-card.png)

![When a release lands: a kaleidoscope tunnel, spiral-galaxy fireworks, Amos tumbling through every hue and RELEASED! swinging in rainbow block letters](docs/shots/release-launch.png)

![The help overlay: every key of the current view by group, the workflows' keys, and the legend of chips](docs/shots/help.png)

More in [docs/keys.md](docs/keys.md) and each workflow's page.

## What you see

- **The list.** Open pull requests across your repos, with a status chip
  (`awaiting review`, `approved by me`, `changes requested`, `DRAFT`), one
  glyph per CI check, the diffstat, the author and the age. A PR that
  nothing asks a review of (no code owner for any file it changes) sits
  apart under `no review needed`, with whether auto-merge is armed. Open
  issues sit below in their own section. `/` filters live as you type, `s` shows PRs
  approved by others, `:` opens any `#N` or `repo#N`.
- **A pull request.** The description and the comment thread rendered as
  markdown (tables, code, terraform plans colored), the review timeline, the
  changed files (`f`) and each file's diff, or the whole diff in `$PAGER`
  (`v`). `A` approves, `C` comments, `T` tags someone, `M` merges an
  approved PR (or one whose branch asks for no review), `D` approves the
  deployments waiting on a merged one that are yours to approve.
- **Your turn.** Every row is someone's move, and the dashboard says whose.
  What is yours is pinned at the top with the key that does it (`D approve
  prod`, `A approve the release`). The cursor starts there, comes back to the next move when you finish
  one, and `n` walks it.
  The summary row counts what is on you, what runs and what waits on
  others. The line above the keys says what to do with the selected row,
  or that nothing is yours and where `n` goes
  ([docs/display.md](docs/display.md#your-turn)).
- **The status line** explains every refusal in words; the header shows a UTC
  clock beside a second zone (`clock_timezone`, New York by default), the
  tighter of the token's REST and GraphQL budgets, and when the next
  refresh lands.
- **Fortress mode** (`d`): everything open as a Dwarf Fortress map over
  Manhattan, Chicago or the Kowloon Walled City. Row is age, lane is repo,
  shape is what it is. Borges's "On Exactitude in Science" lies over the
  map where it covers least (`b` hides it).
- **The room.** While the release window is open, the dashboard is the view
  out of a window from a lamp-lit room at night: curtains, plants, a wall
  clock, a mug on the sill, a framed page of Forster. `w` steps out to the plain dashboard and back
  in; the next window opens in the room again
  ([docs/display.md](docs/display.md#the-room)).

It refreshes in the background every five minutes by default (`r` refreshes
now). It slows down while nobody is watching and catches up the moment
someone is, follows deploys by reading their runs rather than refreshing
everything, and paces itself by the token's budget, so it does not reach
GitHub's rate limit ([docs/display.md](docs/display.md#githubs-budget)).

## Workflows

![A release in flight on the list: its rail is a pip per phase, filled as it goes, with the phase and its clock](docs/shots/release-rail.png)

If your repositories run a bot that speaks one of these protocols, turn the
matching workflow on in the config and dillodash drives it:

| Workflow | What it adds | Doc |
|---|---|---|
| `terraform_approve` | `A` posts `/approve <plan-id>` from the plan digests on the PR, with the destroy count and the maintenance-window choice; plan cards in the detail view; apply outcomes read back | [docs/workflows/terraform-approve.md](docs/workflows/terraform-approve.md) |
| `maintenance_window` | a section of PRs queued for a nightly window, grouped by night with the countdown; `W` posts `/attend`, `/release` and `/window-cancel` on the night's manifest issue | [docs/workflows/maintenance-window.md](docs/workflows/maintenance-window.md) |
| `release_pr` | application releases as PRs into production across many repos, with the staging branch's units by tag (and the go units an approved release leaves for the next cut); `A` on the row or in the detail approves to queue or posts `/release-now` (NOW alone on a release you already approved or the window bumped), the lane's next release and the slot to cancel; `D` for the environment approvals; `M` the last resort when the dispatch can't run | [docs/workflows/release-pr.md](docs/workflows/release-pr.md) |
| `promote` | a section of the changes on their way through a branch-per-tier repo (dev → stage → main): where each one is, its tier's deploy, and `P` to move it one tier on (open the promotion PR, merge it, flip the unit's go or hold tag); optionally every open PR into the first tier in the pull requests section | [docs/workflows/promote.md](docs/workflows/promote.md) |
| `waiting_runs` | a section of Actions runs waiting on an environment approval with no listed PR behind them (a hand-dispatched deploy, an ops run from `main`); `D` approves the environments you review | [docs/workflows/waiting-runs.md](docs/workflows/waiting-runs.md) |
| `deployments` | a section that follows the newest deployment of chosen environments for days (a review or store environment that sits waiting after its run ended): its state, ref and newest status, flagged `stale` and on your turn once an unfinished one has said nothing for `stale_after_hours`; `o` opens it | [docs/workflows/deployments.md](docs/workflows/deployments.md) |
| `failed_runs` | a section of the branches whose newest run of a followed workflow failed (work that lands through a workflow, not a PR), on your turn while the branch exists; deleting the branch or a newer passing run clears it; `o` opens the run | [docs/workflows/failed-runs.md](docs/workflows/failed-runs.md) |

Before any command a bot accepts only from an approver (`/approve`,
`/release-now`, `/attend`, `/release`, `/window-cancel`), dillodash checks
who it would post as: a login listed under `[bots]` is refused (a token in
`GH_TOKEN` or `GITHUB_TOKEN` beats `gh auth login`, and the refusal says
which one), and with `[github] approvers_team = "org/team"` so is a login
outside the team.

Each doc specifies the comment formats the bot must emit, so any CI can be
taught to speak them (`waiting_runs` and `promote` need no bot: they read GitHub's own
APIs). With no workflow configured dillodash is a plain,
fast reviewer.

## Keys

**Shift acts, lowercase looks.** Every key that changes something (on
GitHub, your install or your config) is a capital and asks first; the
lowercase keys only move, open and show. The key bar leads with what you
can do to the selected row, in gold and labeled with what it does there
(`A release NOW`, `A /approve plan-set`, `P open the promotion PR`), and
the line above it says what the row is waiting on.

The essentials: `enter` opens, `A` approves (`m` marks PRs in the list
and `A` then approves the marked set in one confirm), `C` comments, `M` merges,
`D` approves deployments, `X` re-runs or cancels a run, `W` posts
`/attend`, `/release` or `/window-cancel` for a maintenance window, `U` restarts into an
update, `/` filters or searches, `d` is fortress mode, `w` steps out of
the room in the release window (and back in), `z` subdues the dashboard
(nothing moves, grayscale, the clock to the minute; `--subdued` starts that
way), `?` is the help with every key and the glyph legend, `q` quits (`Esc`
clears the filter instead).
Every key, per view, is in [docs/keys.md](docs/keys.md), which is
generated from the key table the dashboard itself runs on.

## More

- [Configuration](docs/configuration.md): every key, with defaults; each
  workflow's keys are in [`config.example.toml`](config.example.toml) and
  its page.
- [Authentication and token permissions](docs/auth.md): what the `gh`
  token needs on each repo, and GitHub Enterprise.
- [Display](docs/display.md): the list columns, the chips, the colorblind
  palette, motion, subdued mode, and `--icons`/`--mono`/`--motion`/`--subdued`.
- [Fonts](docs/fonts.md): the bundled Nerd Font and `gh dillodash font`.
- [Working with an AI agent](docs/agents.md): naming it, its section, handoffs, apply-on-approval repos.
- [Fortress mode](docs/fortress.md).
- [Troubleshooting](docs/troubleshooting.md).
- [Contributing](CONTRIBUTING.md), [Changelog](CHANGELOG.md), [Security](SECURITY.md).

dillodash is [MIT licensed](LICENSE). The bundled Hack Nerd Font Mono is
redistributed under Hack's MIT license and the Bitstream Vera license
([internal/fonts/LICENSE.md](internal/fonts/LICENSE.md)) and the Nerd
Fonts SIL Open Font License 1.1
([internal/fonts/NERD-FONTS-LICENSE.md](internal/fonts/NERD-FONTS-LICENSE.md));
`gh dillodash font license` prints them, and `font install` writes them
beside the font files.
