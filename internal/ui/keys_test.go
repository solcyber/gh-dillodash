package ui

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/widgets"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

var update = flag.Bool("update", false, "rewrite docs/keys.md from the key table")

func repoFile(parts ...string) string {
	return filepath.Join(append([]string{"..", ".."}, parts...)...)
}

// TestKeysDocMatchesTable: docs/keys.md is generated from the table.
func TestKeysDocMatchesTable(t *testing.T) {
	path := repoFile("docs", "keys.md")
	want := KeysDoc()
	if *update {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("docs/keys.md is stale; run: go test ./internal/ui -update")
	}
}

// TestReadmeKeysExist: every key the README's short table names is in
// the table, or is a workflow key the keys doc lists. A letter matches
// its own case only: `W` (a workflow's) is not `w` (the room).
func TestReadmeKeysExist(t *testing.T) {
	src, err := os.ReadFile(repoFile("README.md"))
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{"enter": true, "esc": true, "space": true, "tab": true}
	for i := range bindings {
		for _, k := range bindings[i].Keys {
			if k.Rune != 0 {
				known[string(k.Rune)] = true
			} else {
				known[k.Name] = true
			}
		}
	}
	// the workflows' keys, as the keys doc lists them ("| list | `W` |")
	for _, m := range regexp.MustCompile("(?m)^\\| [^|]+ \\| `(.)` \\|").FindAllStringSubmatch(KeysDoc(), -1) {
		known[m[1]] = true
	}
	text := string(src)
	start := strings.Index(text, "## Keys")
	if start < 0 {
		t.Skip("README has no Keys section")
	}
	section := text[start:]
	if end := strings.Index(section[1:], "\n## "); end > 0 {
		section = section[:end+1]
	}
	re := regexp.MustCompile("`([^`]+)`")
	for _, m := range re.FindAllStringSubmatch(section, -1) {
		k := m[1]
		if strings.HasPrefix(k, "$") || strings.HasPrefix(k, "#") || strings.HasPrefix(k, "/") || strings.Contains(k, " ") || strings.Contains(k, "_") || len(k) > 8 {
			continue // $EDITOR, #N, /approve, a command, a config key
		}
		name := k
		if len([]rune(k)) > 1 {
			name = strings.ToLower(k) // Esc, Enter: a name, not a letter
		}
		if !known[name] {
			t.Errorf("README names key %q, which the table does not bind", k)
		}
	}
}

// TestCoreKeyGuardMatchesTable: the workflow package's reserved keys
// equal the table's list/detail/issue/any keys.
func TestCoreKeyGuardMatchesTable(t *testing.T) {
	got := workflow.CoreKeyIDs()
	want := coreKeyIDs()
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("workflow.coreKeys and the ui key table differ:\n guard %v\n table %v", got, want)
	}
}

// TestKeyBarTrimKeepsQuitAndHelp: narrow bars drop by priority and keep
// q and ? to the last.
func TestKeyBarTrimKeepsQuitAndHelp(t *testing.T) {
	h := newHarness(t)
	h.load()
	for _, w := range []int{120, 60, 40, 24} {
		h.m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		s := h.screen()
		lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
		bar := strings.TrimRight(lines[len(lines)-1], " ")
		if !strings.HasSuffix(bar, "?  help") {
			t.Errorf("%d cols: bar does not end with the help chip: %q", w, bar)
		}
		if w >= 40 && !strings.Contains(bar, " q  quit ") {
			t.Errorf("%d cols: q dropped: %q", w, bar)
		}
		if w >= 120 && !strings.Contains(bar, " j/k  move ") {
			t.Errorf("%d cols: wide bar lacks j/k: %q", w, bar)
		}
	}
	items := []barItem{{"j/k", "move", 80, false}, {"A", "approve", 10, true}, {"q", "quit", 0, false}}
	cells := func(it barItem) int { return len(it.key) + len(it.label) + 4 }
	if got := trimBar(items, 30, cells); len(got) != 2 || got[0].key != "A" || got[1].key != "q" {
		t.Errorf("trim: %+v", got)
	}
	if got := trimBar(items, 1, cells); len(got) != 1 || got[0].key != "q" {
		t.Errorf("trim to nothing keeps q: %+v", got)
	}
}

// TestDispatchCoversEveryBinding: every row of the table has a handler,
// and every key of every view reaches one (or a workflow's) without a
// panic, leaving the view valid.
func TestDispatchCoversEveryBinding(t *testing.T) {
	for i := range bindings {
		if bindings[i].Do == nil {
			t.Errorf("binding %d (%v) has no Do", i, bindings[i].Keys)
		}
	}
	h := newHarness(t)
	h.m.tp.Prompt = func(string, workflow.PromptOpts) (string, bool) { return "", false }
	h.m.tp.Confirm = func(string) bool { return false }
	h.m.tp.Pick = func(string, []string) int { return -1 }
	h.m.tp.RunExternal = func([]string) error { return nil }
	h.load()
	valid := map[string]bool{ViewList: true, ViewDetail: true, ViewFiles: true, ViewPatch: true, ViewFortress: true}
	for i := range bindings {
		b := &bindings[i]
		for _, view := range b.Views {
			for _, k := range b.Keys {
				// put the model in the view the binding is for
				h.m.mu.Lock()
				h.m.overlay, h.m.modal, h.m.action = "", nil, false
				switch view {
				case ViewList, anyView:
					h.m.view = ViewList
				case ViewDetail:
					h.m.view, h.m.detailKind, h.m.detail = ViewDetail, "pr", h.gh.Open[infra].PRs[0]
				case "issue":
					h.m.view, h.m.detailKind, h.m.detail = ViewDetail, "issue", h.gh.Open[infra].Issues[0]
				case ViewFiles:
					h.m.view = ViewFiles
				case ViewPatch:
					h.m.view = ViewPatch
				case ViewFortress:
					h.m.view = ViewFortress
				}
				h.m.mu.Unlock()
				if k == widgets.K("ctrl+c") || k == widgets.R('q') && view == ViewList {
					continue // quits
				}
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Errorf("%v in %s panicked: %v", k, view, r)
						}
					}()
					h.m.handleKey(k)
				}()
				h.pump()
				if !valid[h.m.view] {
					t.Errorf("%v in %s left the view as %q", k, view, h.m.view)
				}
			}
		}
	}
}

// TestHelpGroupsCoverTheTable: every help entry appears once, under its
// group, in a stable order.
func TestHelpGroupsCoverTheTable(t *testing.T) {
	groups := helpGroups()
	var labels []string
	all := ""
	for _, g := range groups {
		labels = append(labels, g.label)
		all += strings.Join(g.entries, "\n") + "\n"
	}
	if lines := packEntries([]string{"aa", "bbb", "cccc"}, 8); strings.Join(lines, "|") != "aa   bbb|cccc" {
		t.Errorf("packEntries: %q", lines)
	}
	if lines := packEntries([]string{"a long entry wider than the line"}, 10); len(lines) < 2 {
		t.Errorf("an entry wider than the line wraps: %q", lines)
	}
	sort.Strings(nil)
	if strings.Join(labels, ",") != "list,detail,files,diff,fortress,anywhere,prompts" {
		t.Errorf("groups %v", labels)
	}
	for _, want := range []string{"D  approve a merged row's or a waiting run's deployments", "D  approve its waiting deployments", "ctrl-c  quit", "HJKL  look by 8"} {
		if strings.Count(all, want) != 1 {
			t.Errorf("help has %q %d times", want, strings.Count(all, want))
		}
	}
}

// TestNoSpacedHyphenSeparators: status text uses an em dash for an
// aside, never " - " (see CONTRIBUTING's style notes).
func TestNoSpacedHyphenSeparators(t *testing.T) {
	fset := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING && strings.Contains(lit.Value, " - ") && !strings.Contains(lit.Value, "->") {
				t.Errorf("%s: %s uses \" - \" as a separator; use an em dash", fset.Position(lit.Pos()), lit.Value)
			}
			return true
		})
	}
}

// TestShiftActsLowercaseLooks is the 2.0 rule: a key that acts is a
// capital, and a capital acts, but for the vim motions (G, N, and the
// fortress's HJKL, which only move).
func TestShiftActsLowercaseLooks(t *testing.T) {
	motions := map[rune]bool{'G': true, 'N': true, 'H': true, 'J': true, 'K': true, 'L': true}
	for i := range bindings {
		b := &bindings[i]
		for _, k := range b.Keys {
			if k.Rune == 0 {
				continue
			}
			upper := k.Rune >= 'A' && k.Rune <= 'Z'
			fortressOnly := len(b.Views) == 1 && b.Views[0] == ViewFortress
			switch {
			case b.Acts && !upper:
				t.Errorf("%q acts but is lowercase (%s)", k.Rune, b.Help)
			case upper && !b.Acts && !(motions[k.Rune] && (fortressOnly || k.Rune == 'G' || k.Rune == 'N')):
				t.Errorf("%q is a capital that does not act (%s)", k.Rune, b.Help)
			}
		}
	}
}

// TestNoRetiredKeysInProse: the README, the example config, the docs and
// every message in the code name the keys as they are since 2.0
// (Shift acts, lowercase looks), never the letters that moved. A message
// that names a key builds it from internal/keymap.
func TestNoRetiredKeysInProse(t *testing.T) {
	// a retired letter named as a key: in backticks, or in the phrasings
	// the messages and comments use
	prose := regexp.MustCompile("`[actpR]`|\\b[actpR] (approves|tags|comments|promotes|moves|restarts|offers|posts|on its row)\\b|\\((A shows|W toggles|R in)|\\b(press|use|re-run) '?[actpR]'?( —| again|\\)|$)|\"[actpR]: |\\b[actpR] releases\\b")
	files := []string{"README.md", "config.example.toml", "internal/config/example.toml", "CONTRIBUTING.md", "main.go"}
	for _, dir := range []string{"docs", "docs/workflows"} {
		ents, err := os.ReadDir(repoFile(dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			// keys.md lists the moved letters on purpose; the changelog
			// and the release-pr history paragraph tell what was
			if strings.HasSuffix(e.Name(), ".md") && e.Name() != "keys.md" && e.Name() != "fortress.md" { // the fortress's own c, d
				files = append(files, dir+"/"+e.Name())
			}
		}
	}
	err := filepath.WalkDir(repoFile("internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(repoFile("."), path)
		files = append(files, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		src, err := os.ReadFile(repoFile(f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.Contains(line, "Before 1.5.3") || strings.Contains(line, "moved := map") || strings.Contains(line, "moved in 2.0") {
				continue // history, and the table of moved letters itself
			}
			if m := prose.FindString(line); m != "" {
				t.Errorf("%s:%d names a retired key (%q): %s", f, i+1, m, strings.TrimSpace(line))
			}
		}
	}
}
