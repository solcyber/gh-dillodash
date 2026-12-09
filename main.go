// Command gh-dillodash is dillodash, a terminal dashboard for reviewing,
// approving, merging and deploying GitHub pull requests, run as a GitHub
// CLI extension: `gh dillodash`.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/colorprofile"
	ghconfig "github.com/cli/go-gh/v2/pkg/config"
	"golang.org/x/term"

	"github.com/solcyber/gh-dillodash/internal/amos"
	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/demo"
	"github.com/solcyber/gh-dillodash/internal/doctor"
	"github.com/solcyber/gh-dillodash/internal/external"
	"github.com/solcyber/gh-dillodash/internal/fonts"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/selfupdate"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/ui"
	"github.com/solcyber/gh-dillodash/internal/workflow"

	// the workflows register themselves
	_ "github.com/solcyber/gh-dillodash/internal/workflow/all"
)

// version is set by the release build (-ldflags "-X main.version=v1.2.3").
// A build from source (gh extension install with no release yet) leaves
// it "dev", and resolveVersion fills it in from the build info.
var version = "dev"

// versionLine is what version prints: the release, and for a bug report
// the commit it was built from, the Go that built it and the platform.
func versionLine() string {
	line := "dillodash " + version
	var extra []string
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				extra = append(extra, s.Value[:7])
			}
		}
	}
	extra = append(extra, runtime.Version(), runtime.GOOS+"/"+runtime.GOARCH)
	return line + " (" + strings.Join(extra, ", ") + ")"
}

// resolveVersion is v unless it is still "dev" and the build info knows
// better: the module version when it is a real one, else the commit
// ("dev+abc1234", "-dirty" when the tree had changes).
func resolveVersion(v string, bi *debug.BuildInfo, ok bool) string {
	if v != "dev" || !ok || bi == nil {
		return v
	}
	if mv := bi.Main.Version; mv != "" && mv != "(devel)" {
		return mv
	}
	rev, dirty := "", false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return v
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		return "dev+" + rev + "-dirty"
	}
	return "dev+" + rev
}

// usage is the help text; the first line carries the version.
func usage() string { return "dillodash " + version + usageBody }

const usageBody = ` — a terminal dashboard for pull requests awaiting you

usage:
  gh dillodash [flags]            open the dashboard
  gh dillodash config check       validate the config, the gh login and the token's reach
                                  (takes the dashboard flags: --config, --repo, ...)
  gh dillodash config pull [OWNER/REPO[:PATH]] [--config PATH] [--host HOST] [--force]
                                  install (or refresh) the config from a repo you can read;
                                  with no repo, refresh from the repo and host it came from;
                                  --force replaces a hand-written config or switches repos
                                  (the old file is kept as config.toml.bak, or a timestamped
                                  .bak when that one exists)
  gh dillodash config init [--config PATH]
                                  write a starter config (never overwrites one)
  gh dillodash font install [--force]
                                  install the bundled Nerd Font (icons = "nerd")
  gh dillodash font check         say whether it is installed and current
  gh dillodash font license       print the font's licenses (also written beside the installed files)
  gh dillodash glyph-test         print every glyph in all three sets and the palette
                                  (checks the terminal font)
  gh dillodash update [--rollback]
                                  install the latest release now, verified, over every install
                                  it may replace (the old binary is kept as .prev); --rollback
                                  puts the .prev back
  gh dillodash amos               say hello to Amos
  gh dillodash version
  gh dillodash help               this text (every command takes --help too)

exit status:
  0  done              1  it ran and failed (an update, a check that failed)
  2  usage, config or sign-in problem          130  interrupted

flags:
  --config PATH      config file (default: $DILLODASH_CONFIG, else
                     $XDG_CONFIG_HOME/dillodash/config.toml, else %APPDATA%\dillodash\config.toml
                     on Windows, else ~/.config/dillodash/config.toml)
  --repo OWNER/NAME  review this repo (repeatable; replaces [reviews] repos)
  --refresh SECS     auto-refresh interval (floor 5)
  --icons SET        nerd | unicode | ascii
  --theme NAME       auto | mono
  --motion MODE      full | off
  --subdued          start subdued: nothing moves, grayscale, the clock to the
                     minute (z toggles it; also [display] subdued)
  --mono             no colors, attributes only (also: NO_COLOR)
  --demo             open the dashboard on an offline fixture, no GitHub needed
  --demo-night       replay a manual release night offline
  --demo-agent       replay a team working with an AI agent offline (apply on approval, a legacy repo, handoffs)
  --trace-requests FILE
                     append one JSON line per GitHub request to FILE: when, who asked (the
                     refresh, a workflow's poll, a detail read, an action), the endpoint's
                     shape with no repo names or numbers, the status and GraphQL's points

environment:
  DILLODASH_CONFIG   the config file, when --config is not given
  DILLODASH_AUTO_UPDATE
                     0 turns installing updates off on this host, 1 on (over [update] auto);
                     any other value warns and changes nothing
  GH_HOST            the GitHub host when [github] host is unset (gh's default otherwise)
  GH_TOKEN, GITHUB_TOKEN
                     a token that overrides the gh login (config check says when one does)
  GH_PAGER, PAGER    the pager for v (diffs) and x (job logs) (default less; more on Windows);
                     one that does not parse warns and falls back
  GH_EDITOR, VISUAL, EDITOR
                     the editor for C and T (default vi; notepad on Windows)
                     (both split as the platform's shell would: on Windows C:\tools\vim.exe stays whole)
  NO_COLOR           no colors, like --mono
`

// cmdUsage is a subcommand's own help: its lines of the usage list (a
// word may name one of a line's alternatives, written a|b), with the
// dashboard flags for config check, which
// takes them. A name no line matches gets the whole usage.
func cmdUsage(name string) string {
	want := strings.Fields(name)
	var entries []string
	inUsage := false
	for _, l := range strings.Split(usageBody, "\n") {
		switch {
		case l == "usage:":
			inUsage = true
			continue
		case inUsage && l == "":
			inUsage = false
		}
		if !inUsage {
			continue
		}
		if strings.HasPrefix(l, "  gh dillodash") {
			entries = append(entries, l)
		} else if len(entries) > 0 {
			entries[len(entries)-1] += "\n" + l
		}
	}
	var out []string
	for _, e := range entries {
		words := strings.Fields(strings.TrimPrefix(strings.TrimSpace(e), "gh dillodash"))
		ok := len(words) >= len(want)
		for i := 0; ok && i < len(want); i++ {
			ok = false
			for _, alt := range strings.Split(words[i], "|") {
				if alt == want[i] {
					ok = true
				}
			}
		}
		if ok {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return usage()
	}
	help := "dillodash " + version + " " + name + "\n\nusage:\n" + strings.Join(out, "\n") + "\n"
	if name == "config check" {
		if i := strings.Index(usageBody, "\nflags:\n"); i >= 0 {
			flags := usageBody[i+1:]
			if j := strings.Index(flags, "\n\n"); j >= 0 {
				flags = flags[:j+1]
			}
			help += "\n" + flags
		}
	}
	return help
}

// typedFlag puts back what the person typed in a flag package error:
// Go names a flag "-bogus" whatever its dashes, and "--bogus" typed must
// read "--bogus" in the message.
func typedFlag(err error, args []string) string {
	msg := err.Error()
	i := strings.LastIndex(msg, " -")
	if i < 0 {
		return msg
	}
	name := msg[i+2:]
	if j := strings.IndexAny(name, " :"); j >= 0 {
		name = name[:j]
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		flagPart, _, _ := strings.Cut(a, "=")
		if strings.HasPrefix(flagPart, "-") && strings.TrimLeft(flagPart, "-") == name {
			return msg[:i+1] + flagPart + msg[i+2+len(name):]
		}
	}
	return msg
}

type repoList []string

func (r *repoList) String() string     { return strings.Join(*r, ",") }
func (r *repoList) Set(s string) error { *r = append(*r, s); return nil }

// subFlags parses a subcommand's flags: define declares them on the
// set, --help prints the usage and returns errHelp, anything else wrong
// is an exit-2 error that names the flag, and a stray word is an
// exit-2 error that names it (a misplaced argument is never ignored).
func subFlags(name string, args []string, define func(*flag.FlagSet)) error {
	_, err := subFlagsArgs(name, args, 0, define)
	return err
}

// subFlagsArgs is subFlags for a command that takes up to max words
// besides its flags, before, between or after them: they come back in
// order. After "--" every word is a word.
func subFlagsArgs(name string, args []string, max int, define func(*flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	if define != nil {
		define(fs)
	}
	var words []string
	for rest := args; len(rest) > 0; {
		if rest[0] == "--" {
			words = append(words, rest[1:]...)
			break
		}
		if rest[0] == "-" || !strings.HasPrefix(rest[0], "-") {
			words, rest = append(words, rest[0]), rest[1:]
			continue
		}
		// the flag package stops at the first word; parse on after it
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Print(cmdUsage(name))
				return nil, errHelp
			}
			return nil, exitError{2, fmt.Errorf("%s: %s (see gh dillodash help)", name, typedFlag(err, args))}
		}
		next := fs.Args()
		if used := len(rest) - len(next); used > 0 && rest[used-1] == "--" {
			words = append(words, next...)
			break
		}
		rest = next
	}
	if len(words) > max {
		return nil, exitError{2, fmt.Errorf("%s: unexpected %q (see gh dillodash help)", name, words[max])}
	}
	return words, nil
}

// isHelp reports whether a word asks for help.
func isHelp(s string) bool { return s == "help" || s == "--help" || s == "-h" }

// startExe is the running binary, read at startup: once an upgrade
// renames a new binary over it, the process's own link names a deleted
// file.
var startExe string

func main() {
	bi, ok := debug.ReadBuildInfo()
	version = resolveVersion(version, bi, ok)
	startExe, _ = os.Executable()
	if err := run(os.Args[1:]); err != nil {
		if !errors.Is(err, errInterrupted) {
			fmt.Fprintln(os.Stderr, "dillodash:", err)
		}
		os.Exit(exitCode(err))
	}
}

type exitError struct {
	code int
	err  error
}

func (e exitError) Error() string { return e.err.Error() }

func (e exitError) Unwrap() error { return e.err }

func exitCode(err error) int {
	var e exitError
	if errors.As(err, &e) {
		return e.code
	}
	return 1
}

// errHelp is what parseFlags returns for --help: the usage was printed
// and the command is done.
var errHelp = errors.New("help requested")

// errInterrupted is the exit-130 error: ctrl-c or SIGINT ended the
// command, and main prints nothing for it.
var errInterrupted = exitError{130, errors.New("interrupted")}

// run dispatches the command line; nil means exit 0.
func run(args []string) error {
	err := dispatch(args)
	switch {
	case errors.Is(err, errHelp):
		return nil
	case errors.Is(err, ui.ErrInterrupted), errors.Is(err, context.Canceled):
		return errInterrupted
	}
	return err
}

func dispatch(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "version", "--version", "-v":
			if err := subFlags("version", args[1:], nil); err != nil {
				return err
			}
			fmt.Println(versionLine())
			return nil
		case "help", "--help", "-h":
			fmt.Print(usage())
			return nil
		case "amos":
			if err := subFlags("amos", args[1:], nil); err != nil {
				return err
			}
			for _, l := range amos.Lines(amos.Options{}) {
				fmt.Println(l)
			}
			return nil
		case "glyph-test":
			// every set side by side: the flag-free check of the font
			if err := subFlags("glyph-test", args[1:], nil); err != nil {
				return err
			}
			theme.Setup(colorprofile.Detect(os.Stdout, os.Environ()), false)
			glyphs.Report(os.Stdout, theme.Palette)
			return nil
		case "config":
			return configCmd(args[1:])
		case "font":
			return fontCmd(args[1:])
		case "update":
			return updateCmd(args[1:], os.Stdout)
		}
	}
	return dashboard(args)
}

type flags struct {
	demo       bool
	demoNight  bool
	demoAgent  bool
	config     string
	repos      repoList
	refresh    int
	refreshSet bool // --refresh was given (0 and below still get the floor warning)
	icons      string
	theme      string
	motion     string
	mono       bool
	subdued    bool
	trace      string // --trace-requests: one JSON line per GitHub request
}

// parseFlags reads the dashboard flags. --help prints the usage and
// returns errHelp; anything else wrong is an exit-2 error that names
// the flag as typed (the flag package's own message, plus where to look).
func parseFlags(args []string) (flags, error) { return parseFlagsFor("", args) }

// parseFlagsFor is parseFlags for a command that takes the dashboard
// flags (config check): --help prints that command's own help.
func parseFlagsFor(cmd string, args []string) (flags, error) {
	var f flags
	fs := flag.NewFlagSet("dillodash", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // one message, ours, on stderr
	fs.Usage = func() {}
	fs.StringVar(&f.config, "config", "", "config path")
	fs.Var(&f.repos, "repo", "owner/name (repeatable)")
	fs.IntVar(&f.refresh, "refresh", 0, "refresh seconds")
	fs.StringVar(&f.icons, "icons", "", "glyph set")
	fs.StringVar(&f.theme, "theme", "", "theme")
	fs.StringVar(&f.motion, "motion", "", "motion")
	fs.BoolVar(&f.mono, "mono", false, "no colors")
	fs.BoolVar(&f.subdued, "subdued", false, "start in subdued mode")
	fs.StringVar(&f.trace, "trace-requests", "", "append one JSON line per GitHub request to this file")
	fs.BoolVar(&f.demo, "demo", false, "run on an offline fixture (no GitHub)")
	fs.BoolVar(&f.demoNight, "demo-night", false, "replay a manual release night offline")
	fs.BoolVar(&f.demoAgent, "demo-agent", false, "run on an offline team that works with an AI agent (apply on approval)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if cmd != "" {
				fmt.Print(cmdUsage(cmd))
			} else {
				fmt.Print(usage())
			}
			return f, errHelp
		}
		return f, exitError{2, fmt.Errorf("%s (see gh dillodash help)", typedFlag(err, args))}
	}
	if fs.NArg() > 0 {
		return f, exitError{2, fmt.Errorf("unknown command %q (see gh dillodash help)", fs.Arg(0))}
	}
	fs.Visit(func(fl *flag.Flag) {
		if fl.Name == "refresh" {
			f.refreshSet = true
		}
	})
	if n := btoi(f.demo) + btoi(f.demoNight) + btoi(f.demoAgent); n > 1 {
		return f, exitError{2, errors.New("--demo, --demo-night and --demo-agent are different replays: pass one")}
	}
	return f, nil
}

func (f flags) overrides() config.Overrides {
	ov := config.Overrides{Repos: f.repos, Icons: f.icons, Theme: f.theme, Motion: f.motion, Mono: f.mono, Subdued: f.subdued}
	if f.refreshSet {
		r := f.refresh
		ov.RefreshSecs = &r
	}
	return ov
}

// loadConfig finds and loads the config, printing its warnings to warn
// (nil prints none: config check reports them itself).
func loadConfig(f flags, warn io.Writer) (*config.Config, error) {
	path, err := config.FindPath(f.config, os.Getenv)
	if err != nil {
		return nil, exitError{2, err}
	}
	if path == "" {
		return nil, exitError{2, fmt.Errorf("no config found (looked for %s); run: gh dillodash config init", config.DefaultPath(os.Getenv))}
	}
	cfg, err := config.Load(path, f.overrides())
	if err != nil {
		return nil, exitError{2, err}
	}
	if warn != nil {
		for _, w := range cfg.Warnings {
			fmt.Fprintln(warn, "warning:", w)
		}
	}
	return cfg, nil
}

// setupDisplay applies the glyph set, the color tier and the motion mode.
func setupDisplay(cfg *config.Config) {
	ui.UseGlyphs(glyphs.Set(cfg.Display.Icons))
	mono := cfg.Display.Theme == "mono" || os.Getenv("NO_COLOR") != ""
	theme.Setup(colorprofile.Detect(os.Stdout, os.Environ()), mono)
	fx.Motion = cfg.Display.Motion
	ui.SetSubdued(cfg.Display.Subdued)
	scenes.Mascot = cfg.Display.Mascot
}

// dashboard runs the TUI. Signals are handled in two phases: before the
// TUI a signal context covers the auth check and the login pause, and
// it is stopped before ui.Run, because Bubble Tea handles SIGINT and
// SIGTERM itself while the terminal is in raw mode and masks them while
// $PAGER or $EDITOR has the terminal (a ctrl-c inside less must not kill
// the dashboard behind it).
func dashboard(args []string) error {
	f, err := parseFlags(args)
	if err != nil {
		return err
	}
	if f.demo || f.demoNight || f.demoAgent {
		return runDemo(context.Background(), f)
	}
	cfg, err := loadConfig(f, os.Stderr)
	if err != nil {
		return err
	}
	if w := autoUpdateEnv(cfg, os.Getenv); w != "" {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	if w := external.PagerWarning(); w != "" {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	restore := ui.DecodeRestore(os.Getenv(ui.RestoreEnv))
	os.Unsetenv(ui.RestoreEnv) // the next restart sets its own
	if err := needTerminal(); err != nil {
		return err
	}
	usage := ghapi.NewUsage()
	if f.trace != "" {
		tf, err := os.OpenFile(f.trace, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return exitError{2, fmt.Errorf("--trace-requests: %w", err)}
		}
		defer tf.Close()
		usage.SetTrace(tf)
	}
	gh, err := newClient(ghapi.Options{Host: cfg.GitHub.Host, Version: version, Usage: usage})
	if err != nil {
		return exitError{2, err}
	}
	sig, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// fail fast (and loudly, outside the TUI) if the token is bad, and
	// warn if gh's active account is not the one the config expects
	me, err := gh.Whoami(sig)
	if err != nil {
		if sig.Err() != nil {
			return errInterrupted
		}
		return exitError{2, fmt.Errorf("GitHub auth failed on %s: %w (gh auth status shows the account; gh auth login signs in)", gh.Host(), err)}
	}
	if err := refuseBot(cfg, me, gh.TokenSource()); err != nil {
		return err
	}
	if cfg.GitHub.Login != "" && !strings.EqualFold(cfg.GitHub.Login, me) {
		fmt.Fprintf(os.Stderr, "warning: config expects login %q but gh is signed in as %q\n", cfg.GitHub.Login, me)
		fmt.Fprintln(os.Stderr, "actions will be performed as", me, "(gh auth switch changes it); Ctrl-C now to abort")
		select {
		case <-time.After(3 * time.Second):
		case <-sig.Done():
			return errInterrupted
		}
	}
	stop() // from here Bubble Tea owns the signals
	setupDisplay(cfg)
	wf, err := workflow.Load(cfg, cfg.Reviews.Repos)
	if err != nil {
		return exitError{2, err}
	}
	err = ui.Run(context.Background(), ui.Options{
		Config: cfg,
		// [github] allowed_repos: writes anywhere else are refused here,
		// under every key that posts
		GH:        ghapi.WithAllowedRepos(gh, cfg.GitHub.AllowedRepos),
		Workflows: wf,
		Me:        me,
		Host:      gh.Host(),
		Version:   version,
		Updater:   newChecker(gh),
		Restore:   restore,
		WhatsNew:  whatsNewOnce(),
		Usage:     usage,
	})
	var re *ui.RestartError
	if errors.As(err, &re) {
		return restart(re.Restore)
	}
	return err
}

// autoUpdateEnv applies DILLODASH_AUTO_UPDATE over [update] auto: a
// pulled org config replaces the file, so one host pins itself here. A
// value it does not know changes nothing and comes back as a warning.
func autoUpdateEnv(cfg *config.Config, getenv func(string) string) string {
	auto, set, err := config.AutoUpdateEnv(getenv(config.AutoUpdateVar))
	if set {
		cfg.Update.Auto = auto
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// restart runs the binary this process started from (now the new
// release) with the same arguments and the place to restore. The
// dashboard has already quit and given the terminal back.
func restart(r ui.Restore) error {
	if startExe == "" {
		return exitError{1, errors.New("couldn't restart: the running binary's path is unknown; start dillodash again")}
	}
	env := []string{ui.RestoreEnv + "=" + r.Encode()}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, ui.RestoreEnv+"=") {
			env = append(env, kv)
		}
	}
	if err := execSelf(startExe, append([]string{startExe}, os.Args[1:]...), env); err != nil {
		return exitError{1, fmt.Errorf("couldn't restart %s: %w; start dillodash again", startExe, err)}
	}
	return nil
}

// updateCmd is `dillodash update [--rollback]`: install the latest
// release now (whatever [update] auto says: asking is consent), or put
// the .prev binaries back.
func updateCmd(args []string, w io.Writer) error {
	var rollback bool
	if err := subFlags("update", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&rollback, "rollback", false, "put the .prev binaries back")
	}); err != nil {
		return err
	}
	var gh client
	if c, err := newClient(ghapi.Options{Host: "github.com", Version: version}); err == nil {
		gh = c
	} else if !rollback {
		return exitError{2, fmt.Errorf("update reads its releases from github.com: %w; run: gh auth login --hostname github.com", err)}
	}
	u := newChecker(gh)
	if rollback {
		res := u.Installer.Rollback()
		for _, p := range res.Updated {
			fmt.Fprintf(w, "rolled back %s (its replacement is now the .prev)\n", p)
		}
		for _, n := range res.Notes {
			fmt.Fprintf(w, "  note: %s\n", n)
		}
		if res.Err != nil {
			return exitError{1, res.Err}
		}
		fmt.Fprintln(w, "restart dillodash to run it; DILLODASH_AUTO_UPDATE=0 pins this host until you update by hand")
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runUpdate(ctx, u, w)
}

// runUpdate checks, installs and reports.
func runUpdate(ctx context.Context, u *selfupdate.Updater, w io.Writer) error {
	st := u.Check(ctx, true)
	if st.Latest == "" {
		why := st.Err
		if why == "" {
			why = "no answer"
		}
		return exitError{1, fmt.Errorf("couldn't read the latest release (%s): check gh auth status --hostname github.com, or by hand: %s", why, selfupdate.ManualHint)}
	}
	fmt.Fprintf(w, "dillodash %s; the latest release is %s\n", st.Running, st.Latest)
	if !selfupdate.Comparable(st.Running) {
		return exitError{1, fmt.Errorf("%s is not a release build, and update replaces release builds only; run: gh extension install solcyber/gh-dillodash", st.Running)}
	}
	// the running build may be current while another install (the gh
	// extension, a binary on PATH) is not: update brings every one up
	selfCurrent := !st.Stale()
	if selfCurrent {
		behind := u.Installer.Behind(st.Latest)
		if len(behind) == 0 {
			fmt.Fprintln(w, "already current")
			return nil
		}
		for _, i := range behind {
			fmt.Fprintf(w, "this build is current; %s runs %s\n", i.Path, i.Version)
		}
	}
	u.Installer.ClearSkip() // an explicit update wants the release, rolled back from or not
	res := u.Install(ctx, st)
	for _, p := range res.Updated {
		fmt.Fprintf(w, "installed %s over %s (the old one is %s.prev)\n", res.Version, p, p)
	}
	for _, n := range res.Notes {
		fmt.Fprintf(w, "  note: %s\n", n)
	}
	if res.Err != nil {
		return exitError{1, fmt.Errorf("%s NOT installed: %v; by hand: %s", st.Latest, res.Err, selfupdate.ManualHint)}
	}
	if len(res.Updated) == 0 {
		return exitError{1, fmt.Errorf("%s NOT installed: no install here can be replaced in place (the notes above say why; gh dillodash config check lists them); by hand: %s", st.Latest, selfupdate.ManualHint)}
	}
	if notes := firstLines(st.Notes, 8); notes != "" {
		fmt.Fprintf(w, "what changed in %s:\n%s\n", res.Version, notes)
	}
	if selfCurrent {
		fmt.Fprintf(w, "this dillodash already runs %s: no restart needed\n", st.Running)
		return nil
	}
	fmt.Fprintln(w, "restart dillodash to run it (U in a running dashboard)")
	return nil
}

// firstLines is the release notes' opening paragraph, indented, at most
// n lines: it stops at the first blank line or heading after some text,
// so a list is never cut mid-item.
func firstLines(s string, n int) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(l, "\r")
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			if len(out) > 0 {
				break
			}
			continue
		}
		if len(out) == n {
			out[n-1] += " …"
			break
		}
		out = append(out, "  "+l)
	}
	return strings.Join(out, "\n")
}

// findOptions say where this machine's dillodash installs live.
func findOptions() selfupdate.FindOptions {
	return selfupdate.FindOptions{
		Exe: startExe, Running: version, DataDir: ghconfig.DataDir(),
		Path: os.Getenv("PATH"), GOOS: runtime.GOOS, Version: runVersion,
	}
}

// runVersion asks another dillodash binary its version (config check
// only), bounded so a hung binary can't hold the report.
func runVersion(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	return string(out), err
}

// newChecker is the build check and the installer: the latest release
// is read from github.com through gh's login (the dashboard's own client
// when it talks to github.com). With no token for github.com the check
// only reads its cache and nothing is installed. Tests replace it.
var newChecker = func(gh client) *selfupdate.Updater {
	var src selfupdate.Source
	var dl selfupdate.Downloader
	if s, ok := gh.(selfupdate.Source); ok && gh != nil && gh.Host() == "github.com" {
		src = s
	} else if c, err := newClient(ghapi.Options{Host: "github.com", Version: version}); err == nil {
		src, _ = c.(selfupdate.Source)
	}
	dl, _ = src.(selfupdate.Downloader)
	home, _ := os.UserHomeDir()
	find := findOptions()
	return &selfupdate.Updater{
		Checker: &selfupdate.Checker{Src: src, Path: selfupdate.CachePath(os.Getenv, home), Find: find},
		Installer: &selfupdate.Installer{DL: dl, Run: runProgram, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Find: find,
			SkipPath: skipPath(home)},
	}
}

// skipPath is where a rollback records the release it left, beside the
// release cache ("" when there is no cache directory).
func skipPath(home string) string {
	if p := selfupdate.CachePath(os.Getenv, home); p != "" {
		return filepath.Join(filepath.Dir(p), "rolled-back-from")
	}
	return ""
}

// runProgram runs argv (gh attestation verify) and returns its combined
// output, bounded so a hung gh can't hold an install.
func runProgram(ctx context.Context, argv []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
}

// buildCheck is config check's build report: a fresh check, and every
// install found.
func buildCheck(ctx context.Context) (selfupdate.Status, []selfupdate.Install) {
	c := newChecker(nil)
	return c.Check(ctx, true), selfupdate.Find(c.Find)
}

// client is what main needs of a GitHub client.
type client interface {
	ghapi.Client
	Host() string
	TokenSource() string
}

// newClient builds the real client; tests replace it.
var newClient = func(opts ghapi.Options) (client, error) {
	c, err := ghapi.New(opts)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// isTerminal reports whether fd is a terminal; tests replace it.
var isTerminal = func(fd uintptr) bool { return term.IsTerminal(int(fd)) }

// needTerminal refuses to draw the TUI into a pipe or a file.
func needTerminal() error {
	if !isTerminal(os.Stdin.Fd()) || !isTerminal(os.Stdout.Fd()) {
		return exitError{2, errors.New("the dashboard needs a terminal on stdin and stdout; gh dillodash config check works without one")}
	}
	return nil
}

// refuseBot refuses to run the dashboard as a login listed in [bots]
// (or any *[bot] account): every key that posts would sign as the bot,
// and the audit trail of who approved only means something when it is
// the human who decided. The usual cause is a CI shell's GH_TOKEN
// leaking into the terminal, so the hint names the token source.
func refuseBot(cfg *config.Config, me, source string) error {
	if !cfg.Bots.IsBot(me) {
		return nil
	}
	return exitError{2, fmt.Errorf("signed in as %s, a bot login ([bots] logins, or the [bot] suffix); dillodash posts reviews, comments and merges as the signed-in user, so it will not run as a bot — %s", me, doctor.BotHint(source))}
}

// runDemo opens the dashboard on the offline fixture. The display flags
// apply; --config, --repo and --trace-requests are refused, not ignored:
// the fixture has its own config and repos, and makes no requests.
func runDemo(ctx context.Context, f flags) error {
	for _, c := range []struct {
		flag string
		set  bool
	}{{"--config", f.config != ""}, {"--repo", len(f.repos) > 0}, {"--trace-requests", f.trace != ""}} {
		if c.set {
			return exitError{2, fmt.Errorf("%s does not apply to a demo: it runs on its own fixture, offline (see gh dillodash help)", c.flag)}
		}
	}
	// the flags are checked as the dashboard checks them: a bad value is
	// refused, never shown back as if it took
	for _, c := range []struct {
		flag, v string
		choices []string
	}{{"--icons", f.icons, config.IconChoices}, {"--motion", f.motion, config.MotionChoices}, {"--theme", f.theme, config.ThemeChoices}} {
		if err := config.CheckChoice(c.flag, c.v, c.choices); err != nil {
			return exitError{2, err}
		}
	}
	cfg := demo.Config()
	var gh ghapi.Client = demo.Client()
	me := demo.Me
	if f.demoAgent {
		cfg, gh, me = demo.AgentConfig(), demo.AgentClient(), demo.AgentMe
	}
	if f.demoNight {
		clock.Now = demo.NightClock() // the night reads the same whenever it is replayed
		cfg, gh = demo.NightConfig(), demo.NightClient(demo.NightStart).GH
	}
	if f.icons != "" {
		cfg.Display.Icons = f.icons
	}
	if f.motion != "" {
		cfg.Display.Motion = f.motion
	}
	if f.theme != "" {
		cfg.Display.Theme = f.theme
	}
	if f.mono {
		cfg.Display.Theme = "mono"
	}
	if f.subdued {
		cfg.Display.Subdued = true
	}
	if f.refreshSet {
		cfg.Display.RefreshSecs = f.refresh
		if f.refresh < config.MinRefreshSecs {
			fmt.Fprintf(os.Stderr, "warning: --refresh: %d is below the floor of %d, using %d\n", f.refresh, config.MinRefreshSecs, config.MinRefreshSecs)
			cfg.Display.RefreshSecs = config.MinRefreshSecs
		}
	}
	if err := needTerminal(); err != nil {
		return err
	}
	setupDisplay(cfg)
	wf, err := workflow.Load(cfg, cfg.Reviews.Repos)
	if err != nil {
		return err
	}
	if len(cfg.GitHub.AllowedRepos) > 0 {
		gh = ghapi.WithAllowedRepos(gh, cfg.GitHub.AllowedRepos)
	}
	return ui.Run(ctx, ui.Options{Config: cfg, GH: gh, Workflows: wf, Me: me, Host: "github.com", Version: version + " demo"})
}

func configCmd(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		if len(args) > 0 {
			fmt.Print(cmdUsage("config"))
			return errHelp
		}
		return exitError{2, errors.New("config: check, pull or init? (see gh dillodash help)")}
	}
	switch args[0] {
	case "check":
		f, err := parseFlagsFor("config check", args[1:])
		if err != nil {
			return err
		}
		cfg, err := loadConfig(f, nil) // the report prints the warnings, once
		if err != nil {
			return err
		}
		autoUpdateEnv(cfg, os.Getenv) // report what the dashboard would do; the report names a bad value
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return checkExit(doctor.Run(ctx, os.Stdout, cfg, version, buildCheck))
	case "pull":
		var path, host string
		var force bool
		// OWNER/REPO[:PATH] before, between or after the flags:
		// "--force acme/x" switches repos as "acme/x --force" does
		words, err := subFlagsArgs("config pull", args[1:], 1, func(fs *flag.FlagSet) {
			fs.StringVar(&path, "config", "", "config path")
			fs.StringVar(&host, "host", "", "GitHub host")
			fs.BoolVar(&force, "force", false, "replace a hand-written config or switch repos")
		})
		if err != nil {
			return err
		}
		spec := ""
		if len(words) > 0 {
			spec = words[0]
		}
		if path == "" {
			path = config.InstallPath(os.Getenv)
		}
		if spec == "" && host == "" {
			// a bare pull refreshes from where the file came from, its
			// host included
			if data, err := os.ReadFile(path); err == nil {
				if src, ok := config.ParseSource(data); ok {
					host = src.Host
				}
			}
		}
		gh, err := newClient(ghapi.Options{Host: host, Version: version})
		if err != nil {
			return exitError{2, err}
		}
		return pullConfig(context.Background(), gh, spec, path, force, os.Stdout)
	case "init":
		var path string
		if err := subFlags("config init", args[1:], func(fs *flag.FlagSet) {
			fs.StringVar(&path, "config", "", "config path")
		}); err != nil {
			return err
		}
		if path == "" {
			path = config.InstallPath(os.Getenv)
		}
		if _, err := os.Stat(path); err == nil {
			return exitError{2, fmt.Errorf("%s already exists: edit it, then gh dillodash config check (config pull replaces it with your org's)", path)}
		}
		if err := config.WriteFileAtomic(path, []byte(config.Example()), 0o600); err != nil {
			return err
		}
		fmt.Printf("wrote %s — set [reviews] repos, then: gh dillodash config check\n", path)
		return nil
	}
	return exitError{2, fmt.Errorf("config: unknown subcommand %q (see gh dillodash help)", args[0])}
}

// checkExit is config check's exit: 2 when it could not start (not
// signed in, the starter's placeholder repo), as help says of sign-in
// and config problems; 1 for anything else it found broken.
func checkExit(err error) error {
	if errors.Is(err, doctor.ErrSetup) {
		return exitError{2, err}
	}
	return err
}

// backup keeps a copy of path as path.bak before an overwrite, when the
// file exists.
func backup(path string, w io.Writer) error {
	dst, err := config.Backup(path, clock.Now())
	if err == nil && dst != "" {
		fmt.Fprintf(w, "kept the old %s as %s\n", filepath.Base(path), dst)
	}
	return err
}

func fontCmd(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		if len(args) > 0 {
			fmt.Print(cmdUsage("font"))
			return errHelp
		}
		return exitError{2, errors.New("font: install, check or license? (see gh dillodash help)")}
	}
	if args[0] == "license" || args[0] == "licence" {
		if err := subFlags("font license", args[1:], nil); err != nil {
			return err
		}
		fmt.Printf("%s %s is redistributed under these licenses:\n\n", fonts.Family, fonts.Version)
		for _, l := range fonts.Licenses() {
			fmt.Printf("==== %s ====\n\n%s\n", l.Name, l.Data)
		}
		return nil
	}
	if args[0] != "install" && args[0] != "check" {
		return exitError{2, fmt.Errorf("font: unknown subcommand %q (see gh dillodash help)", args[0])}
	}
	var force bool
	var flags func(*flag.FlagSet)
	if args[0] == "install" { // check only reads: --force means nothing there
		flags = func(fs *flag.FlagSet) { fs.BoolVar(&force, "force", false, "reinstall even when current") }
	}
	if err := subFlags("font "+args[0], args[1:], flags); err != nil {
		return err
	}
	o := fonts.Options{Out: os.Stdout, Force: force}
	var res fonts.Result
	var err error
	switch args[0] {
	case "install":
		res, err = fonts.Install(o)
	case "check":
		res, err = fonts.Check(o)
	}
	if err != nil {
		return err
	}
	for _, p := range res.Installed {
		fmt.Println("current:", p)
	}
	for _, p := range res.Missing {
		fmt.Println("missing:", p)
	}
	for _, n := range res.Notes { // the SSH hint, over SSH, is one of them
		fmt.Println(n)
	}
	if args[0] == "check" && len(res.Missing) > 0 {
		return exitError{1, fmt.Errorf("%d font file(s) missing or outdated: gh dillodash font install", len(res.Missing))}
	}
	return nil
}

// pullConfig installs or refreshes the config from a repo: it fetches
// the file through the gh token, refuses one the parser rejects, and
// stamps the installed copy with its source (the host included) so a
// bare `config pull` refreshes it and `config check` can tell whether
// it is current.
func pullConfig(ctx context.Context, gh ghapi.Client, spec, path string, force bool, w io.Writer) error {
	var src config.Source
	var installed []byte
	if data, err := os.ReadFile(path); err == nil {
		installed = data
	}
	old, stamped := config.ParseSource(installed)
	if spec == "" {
		if !stamped {
			return exitError{2, fmt.Errorf("%s was not pulled from a repo; say where: gh dillodash config pull OWNER/REPO", path)}
		}
		src = old
		src.Body = ""
	} else {
		s, err := config.ParseSpec(spec)
		if err != nil {
			return exitError{2, err}
		}
		src = s
	}
	if h, ok := gh.(interface{ Host() string }); ok {
		src.Host = h.Host()
	}
	// never silently replace a config someone wrote by hand, or switch
	// the repo (or host) it follows: both need --force, and keep a .bak
	if len(installed) > 0 && !force {
		switch {
		case !stamped:
			return exitError{2, fmt.Errorf("%s exists and was not pulled from a repo; pass --force to replace it (a copy goes to %s.bak)", path, path)}
		case !old.Same(src):
			return exitError{2, fmt.Errorf("%s was pulled from %s, not %s; pass --force to switch (a copy goes to %s.bak)", path, old.Where(), src.Where(), path)}
		}
	}
	raw, sha, err := gh.FileContents(ctx, src.Repo, src.Path, "")
	if err != nil {
		return fmt.Errorf("couldn't read %s: %w", src.Spec(), err)
	}
	cfg, err := config.Parse(config.StripHeader(raw), src.Spec(), config.Overrides{})
	if err != nil {
		return fmt.Errorf("refusing to install %s: it does not validate:\n%w", src.Spec(), err)
	}
	for _, warn := range cfg.Warnings {
		fmt.Fprintln(w, "warning:", warn)
	}
	if stamped && !force && old.Same(src) && old.SHA == sha && !config.Edited(installed) {
		fmt.Fprintf(w, "%s is current: %s @ %s (pulled %s)\n", path, src.Spec(), model.ShortSHA(sha), old.At.Local().Format("2006-01-02 15:04"))
		return nil
	}
	src.SHA, src.At = sha, clock.Now()
	// a pulled file edited by hand since is kept too: a refresh must not
	// throw away a local change without a copy
	if len(installed) > 0 && (!stamped || !old.Same(src) || config.Edited(installed)) {
		if err := backup(path, w); err != nil {
			return err
		}
	}
	if err := config.WriteFileAtomic(path, config.StampPulled(src, raw), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(w, "installed %s from %s @ %s\n", path, src.Spec(), model.ShortSHA(sha))
	fmt.Fprintln(w, "next: gh dillodash config check")
	return nil
}

// whatsNewStart is the card a machine's first start shows: how to read
// the dashboard, not what moved since 1.x (no 1.x install is left).
const whatsNewStart = `dillodash: what waits on you, and the key that moves it.

"your turn", pinned at the top, is what waits on you: a deploy to approve, a release or a review to approve, your own PR stuck on something only you can clear. Each row ends with the key that moves it on; n and N walk them. Everything else says who it waits on, or that it is running.

Shift acts, lowercase looks: every key that changes something (A approve, M merge, C comment, D approve a deploy) is a capital and asks first; lowercase keys only move, open and show. enter opens a row, m marks PRs you have read so A approves them together, and ? lists every key.

Any key closes this.`

const whatsNew27 = `dillodash 2.7: whose move is it.

"your turn", pinned at the top, is what waits on you: a deploy to approve, a release or a review to approve, your own PR stuck on something only you can clear. Each row ends with the key that moves it on (D approve prod). The cursor starts there; n and N walk it. Everything else says who it waits on, or that it is running and when it lands. Gold means your move and nothing else.

The line above the keys says what to do with the selected row. The summary counts what is on you, what runs and what waits on others; the terminal title says it too.

It also spends GitHub's budget only on a screen someone is reading: slower while you are away, current the moment you are back. Any key closes this.`

const whatsNew221 = `dillodash 2.21: approve a set; see what needs no review.

m marks a PR you have read: one you opened, at the head and base you read (not one you wrote). With marks, A in the list approves exactly the marked PRs in one confirm: a review pinned to each marked head, and on a terraform PR the plain /approve before it. A PR that would need a question (a destroy count, a reason, a choice of plans), needs no review, or moved or was retargeted since you marked it, is left out with why. Esc twice clears the marks.

A PR that nothing on its branch asks a review of (no code owner for any file it changes) sits apart under "no review needed", with whether auto-merge is armed. It is not your turn; A on it asks whether to approve anyway. Any key closes this.`

// whatsNewOnce is a card the first time this machine starts a release
// that changes how it is used, a restart into it included: the start
// card for a machine that never ran dillodash, else the 2.7 "your turn",
// else the 2.21 set approve. A marker in the cache directory remembers each was
// shown.
func whatsNewOnce() string {
	home, _ := os.UserHomeDir()
	p := selfupdate.CachePath(os.Getenv, home)
	if p == "" {
		return ""
	}
	dir := filepath.Dir(p)
	seen := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	mark := func(name string) {
		_ = os.MkdirAll(dir, 0o700)
		_ = os.WriteFile(filepath.Join(dir, name), []byte(version+"\n"), 0o600)
	}
	switch {
	case !seen("seen-2.0"):
		mark("seen-2.0") // a first start: the start card covers every card after it
		mark("seen-2.7")
		mark("seen-2.21")
		return whatsNewStart
	case !seen("seen-2.7"):
		mark("seen-2.7")
		return whatsNew27
	case !seen("seen-2.21"):
		mark("seen-2.21")
		return whatsNew221
	}
	return ""
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
