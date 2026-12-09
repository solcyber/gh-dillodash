# Keys

<!-- generated from internal/ui/keys.go by `go test ./internal/ui -update`; edit the table, not this file -->

**Shift acts, lowercase looks.** A capital changes something (on GitHub, your install or your config) and asks first; a lowercase key only moves, opens or shows. The only capitals that just move are the vim motions `G`, `N` and the fortress's `HJKL`. The key bar leads with the keys that act on the selected row, labeled with what they do there; the line above it says what the row waits on.

| View | Key | Action |
|---|---|---|
| list, files | `j` / `k` | move the cursor (arrows too) |
| detail, diff | `j` / `k` | scroll a line (arrows too) |
| list, detail, files, diff | `g` / `G` / home / end | top / bottom |
| list, detail, files, diff | pgdn / pgup / space | a page down / up |
| list | enter / `l` | open the PR or issue (`l` and → too), on the keypress: the list's copy shows while the rest is read (keys that act wait for it), and a row the cursor rested on is usually read already |
| files | enter / `l` | that file's diff in-app (`l` and → too) |
| list | `n` / `N` | the cursor to the next (`N`: previous) row that is your move, in its own section: a deploy that waits on you, a release or a review to approve, a promotion of yours to merge (the bar shows it while one is; the hint line names where it goes) |
| list | `/` | filter, live as you type: words match the number, title, author, labels and a workflow's own text (a stack, a repo); the cursor keeps its row while it matches, else goes to the first match, and Esc in the prompt puts it back where it was |
| list | esc | clear the filter; with no filter, a second Esc within three seconds clears the marks (Esc never quits: a stray escape from an Alt chord must not close the dashboard) |
| list | `m` | mark the selected PR at its head, only a head you opened and read, never a PR you wrote (`m` again unmarks it, or takes a moved or retargeted mark again once you opened it; Esc twice clears them all); with marks, `A` in the list approves exactly the marked PRs in one confirm: a review pinned to each marked head, and on a terraform PR the plain `/approve` before it. A PR that needs a question (a destroy count, a reason, a choice of plans), moved or was retargeted since it was marked, or needs no review is left out with why and stays marked; a release can't be marked (its own `A` approves its set) |
| list | `s` | show / hide PRs others approved (issues are always all shown) |
| list | `D` | approve the deployments waiting on the selected merged PR, or on the selected waiting run (the bar shows it while `release_pr`, `waiting_runs` or `promote` is on) |
| list | `x` | the Actions runs of the selected row (a release's run, a waiting run, the runs on a PR's commit): read a job's log in `$PAGER` (`X` re-runs, cancels or rejects) |
| list, detail | `X` | act on Actions runs: re-run the failed jobs or every job of the selected row's run, cancel it, or reject the deployment it waits on; or run a workflow the config lists under `[[workflows.dispatch]]` (pick it, fill its inputs, confirm the exact payload; the status line follows the new run) |
| list, detail | `U` | update: restart into the dillodash release installed in the background, and pull the newer config when the header says it is outdated (`config pull`), keeping the view, the selected row and the open PR; it waits for an action in flight (the bar shows it while either is waiting) |
| list, detail | `u` | open the compare view from a stale approval's commit to the head: what changed since the PR was approved, so a re-approve is a look at the delta (the bar shows it while the selected PR's approval is on an older commit) |
| list | `d` | fortress mode: a Dwarf Fortress map of PRs, issues, branches and commits |
| detail | `A` | approve: a workflow may take over (`/approve` with a plan id, a release's queue-or-now choice, or release NOW alone on a release you already approved); otherwise a GitHub review approval after a confirm |
| detail | `M` | merge the open PR once it is approved, or once GitHub says it can merge where the branch asks for no review (the question then says nobody approved it), naming its head so a branch that moved is refused by GitHub; a workflow may refuse or ask its own question first |
| detail | `D` | approve the environment deployments waiting on the open merged PR |
| detail | `x` | the Actions runs of the open PR (its head's, or its merge's once merged, and a release's run): read a job's log in `$PAGER` (`X` acts on them) |
| detail | `C` | comment: type it on the line and Enter posts it; Enter on an empty line opens `$EDITOR` for a longer one |
| detail | `T` | tag someone: pick a repo user, `$EDITOR` opens seeded with the mention, posts as a comment |
| detail | `L` | labels: pick one of the repo's labels to add, or one the item carries (`[x]`) to remove |
| issue | `S` | assign an issue: pick a repo user to assign, or an assignee (`[x]`) to unassign |
| issue | `Z` | close an open issue as completed or as not planned; reopen a closed one (after a confirm) |
| detail | `H` | hand the open PR or issue to the agent: adds `[agent] handoff_label` and, when set, posts `handoff_comment`, after a confirm (an agent that is a GitHub App's bot watches a label, not @-mentions; the bar shows it while `handoff_label` is set) |
| detail | `f` | changed files |
| detail | `v` | the full PR diff in `$PAGER` |
| detail | `/` | search, less-style: smartcase, a `3/17` counter |
| detail | `n` / `N` | next / previous match |
| detail | `m` | raw markdown on/off |
| detail | `q` / `h` / esc | back to the list, or to the fortress map when opened from there (`h`, ← and Esc too; Esc first clears a search) |
| files | `v` | the whole PR diff in `$PAGER` |
| files | `r` | reload the file list (not a dashboard refresh) |
| files | `q` / `h` / esc | back to the PR (`h`, ← and Esc too) |
| diff | `/` | search the diff, less-style |
| diff | `n` / `N` | next / previous match |
| diff | `v` | the whole PR diff in `$PAGER` |
| diff | `q` / `h` / esc | back to the files (`h`, ← and Esc too; Esc first clears a search) |
| fortress | `h` / `j` / `k` / `l` | move the look cursor (arrows too) |
| fortress | `H` / `J` / `K` / `L` | move the look cursor by 8 |
| fortress | tab / shift+tab | jump to the next / previous thing |
| fortress | enter | open the PR or issue under the cursor |
| fortress | `+` / `-` / `=` | zoom to a street a day / fit the city (`=` is `+`) |
| fortress | `c` | the next city: Manhattan, Chicago, the Kowloon Walled City, round again |
| fortress | `b` | show / hide the map's epigraph, Borges's *On Exactitude in Science*, laid where it covers the least of the city (`[display] fortress_epigraph` sets where it starts) |
| fortress | `d` / `q` / esc | back to the list (`q` and Esc too) |
| list | `y` | copy the URL (tmux buffer, the system clipboard, or OSC 52); the status line says which |
| detail, files, diff, fortress | `y` | copy the open PR's, issue's or file's URL, as in the list |
| list, detail, files, diff, fortress | `o` | open the URL in a browser when this host has one; otherwise like `y` |
| list, detail, diff, fortress | `r` | refresh now (also re-checks CI that already finished, and re-tries a repo whose token was fixed) |
| any | `w` | the room: while the release window is open the dashboard is the view out of a window, behind the glass in the middle of a room, as a reminder; `w` steps out to the plain dashboard and back in (the plaque on the wall says so, and the bar shows `w` while you are out). The next window opens in the room again. Outside the window the dashboard is plain and `w` steps into the room any time (the bar shows `w` there too, among the first chips to go when the bar is short) |
| list | `q` | quit (press twice while an action is still talking to GitHub) |
| any | `:` | go to `#N`, `repo#N` or `owner/repo#N`: a PR first, then an issue; a bare `#N` opens the listed row with that number in any repo (release rows too), and asks which when several repos list it |
| any | `?` | help: every key, the glyph legend, the version; `j`/`k` scroll it when it overflows |
| any | `e` | the last status or error message in full (the status line cuts a long one with an ellipsis) |
| any | `z` | subdued mode on or off: nothing moves (no effects, no animation, spinners hold still), every color turns to the gray of the same lightness, and the clock, every countdown and every age show minutes, so an idle dashboard redraws once a minute. It works over the help and while an action runs; a prompt types it. Off restores the motion mode it replaced. `--subdued` or `[display] subdued = true` starts in it |
| any | Ctrl-C | quit (interrupt); inside a prompt it cancels the prompt |
| list | `A` | with marks (`m`): approve exactly the marked PRs in one confirm, wherever the cursor is. Without marks, with `release_pr`, on a release's row: what `A` does in its detail — release NOW alone on a release you approved (or one the window bumped), else approve with the queue-or-now choice |
| list, detail | `W` | with `maintenance_window`: `/attend`, `/release` or `/window-cancel` on the night's manifest issue, or open it |
| list | `P` | with `promote`, on a change's row: move it one tier on — open its promotion PR from the first tier, merge the open promotion PR, or flip the staging unit's go or hold tag (tagging is automatic unless `tag_by_hand`) |
| prompts | enter / esc | submit / cancel (Ctrl-C and Ctrl-G cancel too). Ctrl-U, Ctrl-W, Ctrl-K, Ctrl-A/E, arrows, Home/End edit the line; a paste inserts as one edit. A prompt with a minimum length (a reason) counts down and refuses enter until it is met |
| menus | `j`/`k` + enter, `1`–`9` | choose; esc, `q`, Ctrl-C cancel |
| confirms | `y` | anything else is no |

Esc never quits the list: Alt+key and some terminals' Ctrl+arrow sequences
begin with an escape, so a stray one must never quit.

## The screens

Rendered from the offline demo fixture by `go run ./cmd/screenshot`.

**The list**

![The list: "your turn" at the top, each row with the key that moves it on and what that key does](shots/list.png)

**`/` filters as you type**

![The filter, live as you type: the rows narrow to the words](shots/filter.png)

**`:` goes to a number**

![Go to a number: #N, or repo#N when the repos share numbers](shots/goto.png)

**A pull request's detail**

![A pull request's detail: the header, the description rendered from markdown, then comments and reviews in order](shots/pr-detail.png)

**An issue's detail**

![An issue's detail: labels, assignees, the body and the comments](shots/issue-detail.png)

**`f`: the changed files**

![The changed files of a pull request, with their status and diffstat; enter opens a file's diff](shots/pr-files.png)

**enter on a file: its diff**

![One file's diff in-app, hunks colored; / searches it](shots/pr-diff.png)

**`m` marks, `A` approves the set**

![m marks PRs, then A approves the set in one confirm: each review pinned to the head shown, and a PR that needs a choice left out with why](shots/set-approve.png)

**`?`: the help overlay**

![The help overlay: every key by group, the workflows' keys, and the legend of chips](shots/help.png)

**`d`: fortress mode**

![Fortress mode over Manhattan: every repo as a lane of branches and pull requests, the oldest work furthest north](shots/fortress.png)
