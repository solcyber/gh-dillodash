# Contributing

dillodash is a Go program with no runtime dependencies beyond the GitHub
CLI. `go build ./...` and `go test ./...` are the whole workflow; CI also
runs `go vet`, the tests with `-race` on Linux, macOS and Windows,
`gofmt -l`, `go mod tidy -diff` and `go mod verify`, `staticcheck`
(`go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...`),
`govulncheck`, gitleaks over the whole history and the keyed denylist
(below), so run what you can before a pull request.

## Layout

```
main.go                     the gh extension entry point and subcommands
internal/config             the TOML config: schema, validation, config pull
internal/ghapi              the GitHub client (REST + GraphQL through go-gh), rate limits, CI fallback
internal/model              PRs, issues, comments, checks, decision labels
internal/ui                 the Bubble Tea app: list, detail, files, diff, actions; keys.go is the key table
internal/canvas             the cell buffer every view paints into
internal/text               cell-width text: clipping, ellipses, segments
internal/theme, glyphs      the palette and the three glyph sets
internal/markdown           the markdown renderer with workflow hooks
internal/widgets            prompts, confirms, menus
internal/scenes, fx, amos   splash, wipes, confetti, the launch, Amos
internal/fortress           fortress mode
internal/codeowners         CODEOWNERS: GitHub's pattern subset, for the no review needed section
internal/clock              the clock (clock.Now, the one test patch point; clocktest) and age formatting
internal/deploys            the deploy state of a merged PR's Actions runs
internal/external           $EDITOR, $PAGER, the clipboard, the browser
internal/workflow           the workflow interface and the aggregator
internal/workflow/<name>    the optional workflows
internal/fonts              the embedded Nerd Font, its licenses and the installer
internal/doctor             `config check`
internal/keymap             every key's name, so the bar, the help and the docs agree
internal/selfupdate         the background update: check, verified install, restart
internal/demo               the offline fixture behind --demo and the screenshot
internal/hygiene            the keyed denylist, its test over the tree, cmd/scan and cmd/gen-denylist
cmd/gen-amos                regenerates the Amos sprite from assets/amos.png (rendered from assets/amos-rough.pdf)
cmd/screenshot              renders docs/screenshot.png and docs/shots/ from the demo fixture
```

Three files are generated. Two are checked by tests: `config.example.toml`
at the root is a copy of `internal/config/example.toml` (edit the latter,
then `go test ./internal/config -update`), and `docs/keys.md` is rendered
from the key table in `internal/ui/keys.go` (`go test ./internal/ui
-update`). The third, `internal/amos/sprite_gen.go`, is written by
`cmd/gen-amos` from `assets/amos.png` (`go generate ./internal/amos`); the
amos tests check its size and palette, not that it matches the PNG, so
regenerate it whenever the PNG changes.

## Tests

`go test ./...`. The UI tests drive the model offline on an acme fixture
through the fake GitHub client (`internal/ghapi/fake`); workflow tests use
the scripted app in `internal/workflow/wftest`. A test must never start a
program on the developer's machine: the browser, the clipboard tool and
`$PAGER`/`$EDITOR` go through the model's `testPrompter` hooks, which
`newHarness` scripts (a key that reached the real `open` once filled a
browser with `acme` tabs on every run). Any test that posts
something asserts the exact body, because the bots on the other side
validate it.

Code reads the time from `clock.Now`, never `time.Now`, wherever a test
needs to move it: ages, deadlines, the run follower's give-up. A test
moves it with `clocktest.Freeze(t, at)`, which returns a clock to `Set`
or `Advance` and puts the real one back when the test ends, even when it
fails; a new test uses it rather than assigning `clock.Now` by hand. A new
test waits for a condition (a fake's read count, a channel, the run
follower stepped one look at a time), not for a sleep to pass: a sleep is
a guess that a loaded CI runner gets wrong. A test that must wait on the
wall clock skips under `go test -short`.

Fixtures use a fictional vocabulary: org `acme`, repos `acme/infra`,
`acme/web-portal`, `acme/etl-jobs`, `acme/db-migrations`, `acme/ops`,
`acme/legacy-tf`, teams `acme/ops-approvers` and `acme/release-approvers`,
people `alice`, `bob`, `carol`, `mallory`, `dana`, bot `infra-bot`, and the
agent `ada-ops` ("Ada"). Please keep it; real
organizations, people and incidents do not belong in this repository, and
a test (`TestNoPrivateTerms`) checks for a denylist the maintainers hold.

The denylist is `internal/hygiene/denylist.txt`: keyed hashes (HMAC-SHA256
under `DILLODASH_HYGIENE_KEY`), so neither the list nor a guess can be
checked without the key. Without the key the test runs its structural
checks only and logs that it skipped the rest; CI holds the key and also
runs the same check over a pull request's title, body, branch name and
commit messages (`internal/hygiene/cmd/scan`; on commit messages it skips
the `Co-authored-by` trailers GitHub writes with a `noreply` address,
since the account is on the commit anyway). CI logs are public, so CI
reports hit counts only (`-quiet`) and reads the text from the event
file, never through a step's `env:`, whose values the log prints. Maintainers regenerate the
list with `internal/hygiene/cmd/gen-denylist`; it is never edited by hand.

Issues, comments and edited pull request text are public for good too.
The same rule holds there: describe a problem with the fictional
vocabulary, and keep real repository names, people, run ids and incident
numbers out. A report that cannot be told without them belongs in the
maintainers' private tracker, with a fictional twin here if the fix is
public. The `text-hygiene` workflow scans what the maintainers (the
logins in the `TEXT_HYGIENE_LOGINS` repository secret) write in
issues, comments, reviews and edited pull requests, fails on a hit and
labels it `needs-scrub`. Edit the text, then delete the old revision
from the edit history: an edit alone leaves it readable there.

Workflow logs are public too. A repository variable is not private: the
runner logs every job-level `if:` with its values filled in. Anything
private goes in a secret, read in a step's `env:`, where the log masks it.

Name branches by what they change (`fix/detail-merge-commit`,
`docs/window-rules`), not by who or what wrote them, and commit with a
`noreply` address (`<id>+<login>@users.noreply.github.com`): both are
public for good. A squash merge is authored with the merging account's
own email setting, not the commit's: only the account owner can make that
private, under the account's email settings.

## Running it against a fake

`go run . --demo` opens the dashboard on the fixture without touching
GitHub. Every workflow is on: a release is in flight (the rail and
the mission-control card), a PR is queued for tonight's window, and three
Actions runs wait on an environment, two of them (one workflow, told
apart by run number and trigger) on you. `go run ./cmd/screenshot` renders the same fixture
offline with the embedded font and the theme's colors: `docs/screenshot.png`
(the README's picture) and the gallery in `docs/shots/`, one PNG per shot
in `cmd/screenshot/shots.go`; `-only name,…` renders a few. Regenerate
after a visible change and commit the PNGs. The tests check that every
picture a doc embeds is a shot with its caption (`ui.ShotCaptions`) as
alt text, that every shot is embedded, and that every script still runs
on the fixture and lands where its `Expect` says. A new row in the
fixture moves the cursor-driven scripts, and the test names the shot that
went astray. Fortress shots pin their city (`SnapshotOptions.City`); the
`d` key alone flips a coin.

## Style

`gofmt`, `go vet`, short doc comments that say why. Status messages and
prompts are sentences a person reads under pressure: say what happened and
what to do, name the key. The conventions a test partly enforces:

- Status, notice and error text starts lowercase (proper nouns and keys
  keep their case), has no trailing period, and fits one line; `e` shows
  a long one whole.
- An aside is set off with an em dash (` — `), an instruction follows a
  semicolon, a cause or value a colon. Never ` - `.
- "PR" in status text; "pull request" in prose. Named keys read as on
  the keycap in prose (Esc, Enter, Ctrl-U) and lowercase in the key bar.
  Acronyms keep their case (URL, CI, SHA). "couldn't", not "could not".
- GitHub enums are humanized (`changes requested`); short SHAs are seven
  characters (`model.ShortSHA`).
- US English spelling everywhere: status text, docs, comments and test
  names (canceled, labeled, color, behavior, license). Identifiers, config
  keys and the values GitHub or a bot defines keep their own spelling
  (`cancelled` as a run conclusion). `TestUSSpelling` checks the string
  literals; its exemptions say why each one stays.

A new key goes in the table in `internal/ui/keys.go`: the key bar, the
help overlay and `docs/keys.md` follow from it.

## Releasing

Add the version's section to `CHANGELOG.md` (the release notes are taken
from it), then tag `vX.Y.Z` on `main`. The release workflow runs the test
matrix, builds the binaries for every platform with
`cli/gh-extension-precompile`, attaches them with build attestations, and
`gh extension upgrade dillodash` picks them up. Regenerate
`docs/screenshot.png` first when the list or the detail changed.
