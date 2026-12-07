# Troubleshooting

Start with `gh dillodash config check`: it validates the config, shows
which account `gh` is signed in as, and probes what the token can read in
every repo.

| Symptom | Cause / fix |
|---|---|
| `dillodash vX.Y.Z NOT installed: checksum mismatch …` or `… build attestation not verified …` | The downloaded binary did not match its release, or carries no attestation from this repository's release workflow (or `gh` is missing or older than 2.49). Nothing was replaced. Upgrade by hand with the command the line names, and report a checksum mismatch: it should never happen. |
| `U` in the key bar, `installed — U: restart now` | An update was installed in the background; this session still runs the old binary. `U` restarts into the new one on the same view; a release action asks first. `gh dillodash update --rollback` puts the old binary back. |
| The header's version is gold (`v2.14.0 → v2.15.0`) and the status line says `… is out: gh extension upgrade dillodash` | A newer release is out and this build may lack its fixes; `A`, `M`, `D`, `W` and `P` say so before they run. Run the command it names. `config check` lists every dillodash on the machine: a launcher script on `PATH` runs whatever it wraps, and a second binary of another version is the one you may be starting instead. |
| `not signed in to <host>` or `GitHub auth failed on <host>` at startup | `gh` is not signed in to the host, or its token expired. `gh auth status`, then `gh auth login` (`--hostname` for GHES). A `GH_TOKEN` or `GITHUB_TOKEN` in the environment overrides the `gh` login; `config check` says which is in use. |
| `signed in as <x>, a bot login` at startup, or `login: FAILED: … is a bot login` in `config check` | The token belongs to a login in `[bots] logins` (or one ending in `[bot]`), usually a CI token leaked into the shell. `unset GH_TOKEN` (or `GITHUB_TOKEN`) to use your `gh` login, or `gh auth switch`. dillodash will not post as a bot. |
| A release row with the chip `read in part`, and `<repo>: GitHub read #N in part (<error>)` on the warn line | GitHub answered for that pull request in part: one of its fields failed, so it came back without its checks, reviews and merge state. The row stands on its plain fields; check those on GitHub (`o`) before you approve, or refresh (`r`) to read it whole. `GitHub would not read #N` means not even its plain fields came back, and it is not listed. |
| `the dashboard needs a terminal on stdin and stdout` | Output is piped or redirected. `gh dillodash config check` works without a terminal; the dashboard does not. |
| `warning: config expects login "x" but gh is signed in as "y"` | `gh auth switch`, or change `[github] login`. dillodash continues as `y` after a 3-second pause; ctrl-C if that is wrong. |
| Status line: `rate limited by GitHub — refresh paused Ns` | The token hit its hourly budget (or a secondary limit, which pauses for at least a minute), usually a `refresh_secs` set too tight for a busy day. dillodash pauses and resumes by itself; `r` waits too. Raise the interval if it recurs. |
| Warn line: `rate limited — workflow data paused until …` | A workflow's reads hit the wall after the list landed. The list is current; the workflow sections refresh when the window resets. |
| Status line: `still reading #N — press it again in a moment` | The detail opened on the keypress from the list's copy (or from a read kept more than 15 s) and its full read (description, comments, reviews, a workflow's card) has not landed yet. Keys that act wait for it, so an approval or a merge never runs on half the picture; looking, scrolling and Esc work meanwhile. It lands in about a second; if a read fails the status line says why and `r` reads it again. |
| Status line: `degraded: CI via Actions API failed on <repo> … needs Actions: read` | The token lacks the Actions permission on that repo; its CI column shows `?`. The fallback leaves the repo alone until the next `r`, which re-tries it: fix the token, press `r`. A transient failure (a timeout, a 502) keeps the last known CI and is re-tried next refresh. |
| Warn line: `<repo>: GitHub 502 …` with the other repos listed | One chunk of repos failed to load; the rest are current. It is re-tried next refresh. Only when every repo fails does the whole refresh fail. |
| Warn line: `<repo>: couldn't read N of M open PRs — r retries` | The repo is read in parts because GitHub cannot answer for all its open PRs and their checks in one request (it ends a request after about ten seconds), and some parts failed twice. The PRs that were read are listed; the others are missing until a refresh reads them. |
| Warn line: `<repo>: open PRs not read (…)` | GitHub answered for the repo but not for its PR list. No PR is listed for it; that does not mean none is open. It is re-tried next refresh. |
| CI column empty for a PR | No workflow runs exist for that head (a docs-only change). Distinct from `?`, which means not visible. |
| Warn line: `issues hidden — token needs Issues: read` | The token cannot read issues, so the section is empty. Add the permission. |
| Status line: `repository not visible to this token` | A repo in `[reviews]` is mistyped, or a fine-grained token is still pending org approval or lacks the grant. |
| List says `couldn't load … retrying in Ns` | The refresh failed for every repo (network, 5xx). A repo whose list timed out is read in parts on the same refresh, so a heavy repo alone no longer ends here. It retries in 15 s, 30 s, 60 s … up to the refresh interval; `r` retries now. |
| A status or error line ends in `…` | It was wider than the terminal. `e` opens the whole message in an overlay. |
| Ctrl-C inside `$PAGER` or `$EDITOR` | Returns to the pager or editor as usual; the dashboard is not affected. Ctrl-C on the dashboard itself quits it (exit 130); `q` during an action warns once and quits on a second press. |
| Empty boxes or `?` where icons should be | The terminal's font is not a Nerd Font. `gh dillodash font install`, select "Hack Nerd Font Mono" in the terminal, or `icons = "unicode"`. `gh dillodash glyph-test` shows every glyph. |
| Icons overlap the next column | The font is a Nerd Font but not a **Mono** variant: its icons are wider than one cell. |
| Background looks dark gray, or colors look off | The terminal does not advertise its colors. Use a `TERM` of `xterm-256color` or `tmux-256color`, or set `COLORTERM=truecolor` where the terminal supports it. |
| `y` says `the terminal via OSC 52 (if it allows it)`, but the clipboard is empty | No clipboard tool was found (`pbcopy`, `clip`, `wl-copy`, `xclip`) and the terminal ignores OSC 52, or an old tmux lacks `load-buffer -w`. The URL is on the status line to copy by hand. |
| `write: NO (READ)` or `write: FAILED: every review repo is read-only` in `config check` | The signed-in account has no push on that repo, so `A`, `C`, `M` and `D` would 403. `gh auth switch` to the right account, or ask for write access. `write: not reported` means a fine-grained token, whose grants GitHub does not report as a role; a 403 names a missing grant when it happens. |
| `M` or `D` answers `403 … not accessible by personal access token` | The token needs Contents (merge) or Deployments (approvals) read and write on that repo. The message names it. |
| A PR reads `blocked: …` or `M` says "can't merge yet" | GitHub blocks the merge. dillodash reads the base branch's rules (`rules/branches/<base>`) and names what is missing: `required check "build" failed`, `is still running` or `hasn't reported`; `needs an approval`; `needs a code owner's review`; `changes requested by …`. Once GitHub counts the PR as approved, no review is named, and two runs of one check that disagree are not named either. A check is called unreported only when the PR's whole check list was read. When the rules can't be read, or the block is something they don't name (a deployment, a signature), the text stays general. Classic branch protection is not read. An approved PR whose only block is required checks still running (they run after every push and approval) is not called stuck until one has run 30 minutes; until then the CI column shows it spinning. |
| A merged PR says `stuck? …` | A run on its merge commit has been queued or running longer than `deploy_stuck_secs` (45 minutes by default). Check it in that repo's Actions; dillodash only reads runs, never cancels or re-runs them. |
| A merged PR says `no runner · …` | A job of a run on its merge commit has waited longer than `no_runner_after_secs` (10 minutes by default) with no runner picking it up. Its row on the card names the labels (and runner group) it asks for: check that a runner with those labels is online and that the repository may use its group. Set `no_runner_after_secs = 0` to turn the check off. |
| The `releases` section is missing a repo enrolled today | Discovery is cached for a day. Delete `$XDG_CACHE_HOME/dillodash/release-repos-<org>.json` (default `~/.cache/dillodash/`) and press `r`. |
| A run waiting on an environment is not in `deploys waiting` | Its repo is not in `[workflows.waiting_runs] repos` (`config check` names a repo with a gated environment that a list leaves out; `repos = "auto"` reads every such repo), the warn line says the token cannot read its Actions, or it runs on the merge commit of a merged PR the dashboard lists (a review PR, or a release): then it is that PR's, and `D` on the PR approves it. A run on an open PR's head is listed. |
| Release rows show no CI | The token cannot read the check rollup and lacks `Actions: read` on the release repos; grant it. Release rows use the same Actions fallback as the review list. |
| Too much motion, or a slow SSH link | `--motion off` (or `motion = "off"`). Ambient effects rest by themselves after five minutes without a key. For a screen that holds completely still (no spinners, grayscale, the clock to the minute), press `z` or start with `--subdued`. |
| Detail header says `last 100 of N comments` | GraphQL returns at most 100 comments, the newest. Older ones (and digests in them) are not seen; read the thread on GitHub. |
| A workflow's command "bounced" | dillodash posts the comment; the bot still validates it and replies on the PR or issue. The reply is shown on the next refresh. |

## Small terminals

The layout folds as the terminal narrows: the diffstat goes first, then
the age, the author and the CI glyphs; the titles and the key bar's `?`
stay to the last.

![The list at eighty columns: the diffstat and author go first, the titles stay](shots/list-narrow.png)

![Fifty columns by twelve rows: number, chip and title, and a key bar down to ? help](shots/narrow-50x12.png)
