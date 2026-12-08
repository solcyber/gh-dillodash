// Package external holds the pieces for leaving the terminal: the editor
// and pager commands from the environment, temp files for them, the
// clipboard and the browser. The app itself suspends the TUI around the
// programs these run; this package only runs them.
package external

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/solcyber/gh-dillodash/internal/text"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Hooks tests replace: how a command is run to completion (stdin fed from
// a string), how one is started and left running, where the OSC 52
// escape goes, and which OS this is.
var (
	runCommand   = run
	startCommand = start
	writeTTY     = writeDevTTY
	goos         = runtime.GOOS
)

// splitWords splits a command line into words the way a POSIX shell
// would, enough for $EDITOR and $PAGER values: single quotes keep
// everything literal, double quotes allow \" and \\, a backslash outside
// quotes escapes the next character. An unterminated quote is an error.
func splitWords(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	have := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case ' ', '\t', '\n', '\r':
			if have {
				out = append(out, cur.String())
				cur.Reset()
				have = false
			}
		case '\\':
			if i+1 >= len(s) {
				return nil, errors.New("trailing backslash")
			}
			i++
			cur.WriteByte(s[i])
			have = true
		case '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, errors.New("unterminated single quote")
			}
			cur.WriteString(s[i+1 : i+1+end])
			have = true
			i += end + 1
		case '"':
			i++
			closed := false
			for ; i < len(s); i++ {
				if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
					i++
					cur.WriteByte(s[i])
					continue
				}
				if s[i] == '"' {
					closed = true
					break
				}
				cur.WriteByte(s[i])
			}
			if !closed {
				return nil, errors.New("unterminated double quote")
			}
			have = true
		default:
			cur.WriteByte(c)
			have = true
		}
	}
	if have {
		out = append(out, cur.String())
	}
	return out, nil
}

// splitWindows splits a command line by the Windows rules
// (CommandLineToArgvW), so EDITOR=C:\tools\vim.exe keeps its
// backslashes: whitespace outside double quotes separates words, double
// quotes group, and a backslash is literal unless it comes before a
// double quote (2n backslashes there are n, and the quote opens or
// closes; 2n+1 are n and a literal quote). Single quotes group too, with
// everything inside them literal, as Git Bash users write
// EDITOR='C:\Program Files\Vim\vim.exe'. An unterminated quote is an
// error, as in splitWords.
func splitWindows(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	have, quoted, squoted := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case squoted && c != '\'':
			cur.WriteByte(c)
		case c == '\'' && !quoted:
			squoted = !squoted
			have = true
		case c == '\\':
			n := 0
			for i < len(s) && s[i] == '\\' {
				n++
				i++
			}
			if i < len(s) && s[i] == '"' {
				cur.WriteString(strings.Repeat(`\`, n/2))
				if n%2 == 1 {
					cur.WriteByte('"')
				} else {
					quoted = !quoted
				}
			} else {
				cur.WriteString(strings.Repeat(`\`, n))
				i--
			}
			have = true
		case c == '"':
			quoted = !quoted
			have = true
		case !quoted && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			if have {
				out = append(out, cur.String())
				cur.Reset()
				have = false
			}
		default:
			cur.WriteByte(c)
			have = true
		}
	}
	if quoted {
		return nil, errors.New("unterminated double quote")
	}
	if squoted {
		return nil, errors.New("unterminated single quote")
	}
	if have {
		out = append(out, cur.String())
	}
	return out, nil
}

// splitCommand splits an $EDITOR or $PAGER value by the rules of the
// platform's shell: Windows rules on Windows, POSIX rules elsewhere.
func splitCommand(s string, windows bool) ([]string, error) {
	if windows {
		return splitWindows(s)
	}
	return splitWords(s)
}

// EditorCommand is the editor to run: $GH_EDITOR (the gh convention),
// else $VISUAL, else $EDITOR, else vi (notepad on Windows), split into
// words.
func EditorCommand() ([]string, error) {
	ed := firstEnv("GH_EDITOR", "VISUAL", "EDITOR")
	if ed == "" {
		ed = "vi"
		if goos == "windows" {
			ed = "notepad"
		}
	}
	argv, err := splitCommand(ed, goos == "windows")
	if err != nil {
		return nil, fmt.Errorf("editor %q: %w", ed, err)
	}
	if len(argv) == 0 {
		return nil, fmt.Errorf("editor %q: empty command", ed)
	}
	return argv, nil
}

// PagerCommand is the pager to run: $GH_PAGER (the gh convention), else
// $PAGER, split into words; else less (more on Windows, which has no
// less out of the box). A value that does not split falls back too, and
// PagerWarning says so.
func PagerCommand() []string {
	if argv, _ := pagerFromEnv(); len(argv) > 0 {
		return argv
	}
	if goos == "windows" {
		return []string{"more"}
	}
	return []string{"less"}
}

// PagerWarning is the warning for a $GH_PAGER or $PAGER that does not
// split into a command ("" when it does, or is unset): the dashboard
// and config check print it, since the pager itself runs with the TUI
// suspended.
func PagerWarning() string {
	_, err := pagerFromEnv()
	if err == nil {
		return ""
	}
	fallback := "less"
	if goos == "windows" {
		fallback = "more"
	}
	return fmt.Sprintf("%s; using %s", err, fallback)
}

// pagerFromEnv splits the pager variable, naming it in an error.
func pagerFromEnv() ([]string, error) {
	name := "GH_PAGER"
	p := os.Getenv(name)
	if p == "" {
		name, p = "PAGER", os.Getenv("PAGER")
	}
	if p == "" {
		return nil, nil
	}
	argv, err := splitCommand(p, goos == "windows")
	if err == nil && len(argv) == 0 {
		err = errors.New("empty command")
	}
	if err != nil {
		return nil, fmt.Errorf("%s %q: %w", name, p, err)
	}
	return argv, nil
}

// PagerPrints reports a pager that writes the file straight to the
// terminal and exits (GH_PAGER=cat, gh's way of paging nothing): what it
// printed is gone at the dashboard's next frame unless something waits
// for a key first (HoldForEnter).
func PagerPrints(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	base := strings.ToLower(filepath.Base(argv[0]))
	return strings.TrimSuffix(base, ".exe") == "cat"
}

// PagerFailure says what went wrong with a pager: a non-zero exit is its
// own answer (it ran, and the file may well have been read), anything
// else a start that failed.
func PagerFailure(argv []string, err error) string {
	name := "the pager"
	if len(argv) > 0 {
		name += " (" + argv[0] + ")"
	}
	var st exitStatus
	if errors.As(err, &st) {
		return fmt.Sprintf("%s exited with status %d", name, st.ExitCode())
	}
	return fmt.Sprintf("couldn't start %s: %s", name, err)
}

// holdPrompt is what HoldForEnter says under the command's output.
const holdPrompt = "\n-- press Enter to return to the dashboard --"

// HoldForEnter runs Cmd on the released terminal (Bubble Tea's Exec gives
// it the terminal through the setters) and then waits for Enter, so the
// output of a command that prints and exits (a PagerPrints pager) stays
// up until it is read. Run's error is the command's.
type HoldForEnter struct {
	Cmd *exec.Cmd
	in  io.Reader
	out io.Writer
}

// SetStdin, SetStdout and SetStderr set what the command does not set
// itself, as Bubble Tea's own wrapper does.
func (h *HoldForEnter) SetStdin(r io.Reader) {
	h.in = r
	if h.Cmd.Stdin == nil {
		h.Cmd.Stdin = r
	}
}

func (h *HoldForEnter) SetStdout(w io.Writer) {
	h.out = w
	if h.Cmd.Stdout == nil {
		h.Cmd.Stdout = w
	}
}

func (h *HoldForEnter) SetStderr(w io.Writer) {
	if h.Cmd.Stderr == nil {
		h.Cmd.Stderr = w
	}
}

func (h *HoldForEnter) Run() error {
	err := h.Cmd.Run()
	if h.out != nil && h.in != nil {
		_, _ = io.WriteString(h.out, holdPrompt)
		// a byte at a time: a buffered read would take what is typed
		// after Enter away from the dashboard
		b := make([]byte, 1)
		for empty := 0; empty < 100; {
			n, rerr := h.in.Read(b)
			if rerr != nil || n == 1 && b[0] == '\n' {
				break
			}
			if n == 0 {
				empty++ // a reader that returns nothing must not spin forever
			}
		}
	}
	return err
}

// firstEnv is the first non-empty variable of the names.
func firstEnv(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

// exitStatus is what a non-zero exit looks like (exec.ExitError, or a
// test's stand-in).
type exitStatus interface{ ExitCode() int }

// runTTY runs an interactive program (editor, pager) on the real
// terminal and returns its exit status as the error (an *exec.ExitError
// for a non-zero exit); the default runner of EditInTemp when the app
// gives none (the app gives Bubble Tea's). Ctrl-C meanwhile is swallowed
// here: it reaches the child as well. A handler, not SIG_IGN, which the
// child would inherit across exec.
func runTTY(argv []string) error {
	if len(argv) == 0 {
		return errors.New("empty command")
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	defer signal.Stop(ch)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// EditInTemp opens the editor on a temp file seeded with seed and returns
// the saved text, stripped. ok is false when the editor exited non-zero
// (vim's :cq, the git-commit abort convention); err is set when it could
// not be started. run runs the editor (nil means Run). The file is
// removed in every case.
func EditInTemp(seed string, run func(argv []string) error) (text string, ok bool, err error) {
	argv, err := EditorCommand()
	if err != nil {
		return "", false, err
	}
	if run == nil {
		run = runTTY
	}
	f, err := os.CreateTemp("", "dillodash-*.md")
	if err != nil {
		return "", false, err
	}
	path := f.Name()
	defer os.Remove(path)
	if err := os.Chmod(path, 0o600); err != nil {
		f.Close()
		return "", false, err
	}
	if _, err := f.WriteString(seed); err != nil {
		f.Close()
		return "", false, err
	}
	if err := f.Close(); err != nil {
		return "", false, err
	}
	if err := run(append(argv, path)); err != nil {
		var es exitStatus
		if errors.As(err, &es) {
			return "", false, nil
		}
		return "", false, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(raw), "�")), true, nil
}

// WriteTempDiff writes a PR's diff to a temp file for the pager and
// returns its path and a cleanup that removes it.
func WriteTempDiff(number int, diff string) (path string, cleanup func(), err error) {
	f, err := os.CreateTemp("", fmt.Sprintf("dillodash-%d-*.diff", number))
	if err != nil {
		return "", nil, err
	}
	path = f.Name()
	cleanup = func() { os.Remove(path) }
	// the diff is the PR author's text: no escape but color reaches the pager
	if _, err := f.WriteString(text.ForPager(diff)); err != nil {
		f.Close()
		cleanup()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}

// CopyToClipboard puts s on the clipboard from inside a terminal app,
// over SSH too. Inside tmux, `tmux load-buffer -w` (tmux forwards it to
// the outer terminal's clipboard itself; its default set-clipboard=
// external drops OSC 52 written by applications); otherwise the local
// clipboard tool when the session has one (pbcopy, clip, wl-copy,
// xclip), whose success is real; last an OSC 52 escape straight to the
// tty, which a terminal may silently ignore (Terminal.app does), so its
// word says so. Returns a word for the status line, "" when nothing
// worked.
func CopyToClipboard(s string) (where string) {
	if os.Getenv("TMUX") != "" {
		if runCommand([]string{"tmux", "load-buffer", "-w", "-"}, s) == nil {
			return "tmux buffer + clipboard"
		}
		if runCommand([]string{"tmux", "load-buffer", "-"}, s) == nil {
			return "tmux buffer"
		}
	}
	switch goos {
	case "darwin":
		if runCommand([]string{"pbcopy"}, s) == nil {
			return "pbcopy"
		}
	case "windows":
		if runCommand([]string{"clip"}, s) == nil {
			return "clip"
		}
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" && runCommand([]string{"wl-copy"}, s) == nil {
			return "wl-copy"
		}
		if os.Getenv("DISPLAY") != "" && runCommand([]string{"xclip", "-selection", "clipboard"}, s) == nil {
			return "xclip"
		}
	}
	osc := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\x07"
	if writeTTY(osc) == nil {
		return "the terminal via OSC 52 (if it allows it)"
	}
	return ""
}

// WebLink reports an http or https URL with a host: the only kind
// OpenURL hands to the system opener, which runs whatever handler any
// other scheme has (file:, a custom app's).
func WebLink(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (strings.EqualFold(u.Scheme, "https") || strings.EqualFold(u.Scheme, "http")) && u.Host != ""
}

// OpenURL opens link in a browser when one is reachable (macOS, Windows,
// or an X11 / Wayland session) and reports whether it was started. Not a
// generic opener: on a headless host that would happily run lynx or w3m
// INSIDE this terminal. A link that is not WebLink is never opened.
func OpenURL(link string) bool {
	if !WebLink(link) {
		return false
	}
	var argv []string
	switch {
	case goos == "darwin":
		argv = []string{"open", link}
	case goos == "windows":
		// not cmd /c start: cmd would interpret & | ^ in the URL
		argv = []string{"rundll32", "url.dll,FileProtocolHandler", link}
	case os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "":
		argv = []string{"xdg-open", link}
	default:
		return false
	}
	return startCommand(argv) == nil
}

// run runs argv to completion with stdin fed from input and its output
// discarded, giving up after three seconds.
func run(argv []string, stdin string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(stdin)
	return cmd.Run()
}

// start launches argv detached from the terminal and does not wait.
func start(argv []string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// writeDevTTY writes s to the controlling terminal.
func writeDevTTY(s string) error {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer tty.Close()
	_, err = tty.WriteString(s)
	return err
}
