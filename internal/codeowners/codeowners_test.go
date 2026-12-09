package codeowners

import "testing"

func TestGitHubExamples(t *testing.T) {
	// the examples in GitHub's CODEOWNERS documentation, each line's
	// owner replaced by a name the test can read back through Owned
	cases := []struct {
		file  string
		path  string
		owned bool
	}{
		{"* @alice", "README.md", true},
		{"* @alice", "a/b/c.go", true},
		{"*.js @alice", "src/app.js", true},
		{"*.js @alice", "src/app.go", false},
		{"/build/logs/ @alice", "build/logs/x.log", true},
		{"/build/logs/ @alice", "build/logs/deep/x.log", true},
		{"/build/logs/ @alice", "other/build/logs/x.log", false},
		{"/build/logs/ @alice", "build/logs", false}, // a file named like the directory
		{"docs/* @alice", "docs/getting-started.md", true},
		// GitHub says docs/* leaves docs/build-app/ alone; gitignore would
		// not, and where the readings differ the path counts as owned
		{"docs/* @alice", "docs/build-app/troubleshooting.md", true},
		{"apps/ @alice", "apps/a.go", true},
		{"apps/ @alice", "deep/apps/a.go", true},
		{"/docs/ @alice", "docs/a.md", true},
		{"/docs/ @alice", "x/docs/a.md", false},
		{"**/logs @alice", "logs/a", true},
		{"**/logs @alice", "build/logs/a", true},
		{"**/logs @alice", "deeply/nested/logs/a", true},
		{"/apps/ @alice\n/apps/github", "apps/github/a.go", false},
		{"/apps/ @alice\n/apps/github", "apps/other.go", true},
		{"/scripts/ @alice @bob", "scripts/run.sh", true},
	}
	for _, c := range cases {
		f, err := Parse([]byte(c.file))
		if err != nil {
			t.Fatalf("%q: %v", c.file, err)
		}
		if got := f.Owned(c.path); got != c.owned {
			t.Errorf("%q: Owned(%q) = %v, want %v", c.file, c.path, got, c.owned)
		}
	}
}

// a file shaped like a review-free lane: a default owner, a few
// directories with no owner, files inside them owned again
const laneFile = `# who reviews what
* @acme/infra-approvers

/AGENTS.md            @acme/infra-approvers
/notes/               @acme/infra-approvers

# no owner: these merge without a review
/notes/learned/
/notes/inventory/
/notes/index.md
/notes/learned/*rotation-backlog-* @acme/infra-approvers
/notes/inventory/expiry.md @acme/infra-approvers
/runbooks/hints.d/
/runbooks/hints.d/README.md @acme/infra-approvers
`

func TestALaneFile(t *testing.T) {
	f, err := Parse([]byte(laneFile))
	if err != nil {
		t.Fatal(err)
	}
	for p, owned := range map[string]bool{
		"AGENTS.md":                             true,
		"terraform/live/prod/main.tf":           true,
		"notes/learned/2026-01-02-a-thing.md":   false,
		"notes/learned/deep/b.md":               false,
		"notes/learned/2026-rotation-backlog-x": true,
		"notes/inventory/hosts.md":              false,
		"notes/inventory/expiry.md":             true,
		"notes/index.md":                        false,
		"notes/architecture.md":                 true,
		"runbooks/hints.d/2026-01-02-a-hint.md": false,
		"runbooks/hints.d/README.md":            true,
		"runbooks/break-glass.md":               true,
		"notes/learned":                         true, // a file, not the directory
		"other/notes/learned/x.md":              true,
	} {
		if got := f.Owned(p); got != owned {
			t.Errorf("Owned(%q) = %v, want %v", p, got, owned)
		}
	}
}

func TestNoLineMatchesIsUnowned(t *testing.T) {
	f, err := Parse([]byte("/infra/ @alice\n"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Owned("web/a.go") {
		t.Error("a path no line matches has no owner")
	}
	if (*File)(nil).Owned("x") {
		t.Error("a nil file owns nothing")
	}
}

func TestParseRefusesWhatGitHubDoesNotSupport(t *testing.T) {
	for _, bad := range []string{
		"!/notes/ @alice",
		"/notes/[ab]* @alice",
		`\#notes @alice`,
		"/notes//x @alice",
	} {
		if _, err := Parse([]byte("* @alice\n" + bad + "\n")); err == nil {
			t.Errorf("Parse(%q) succeeded; want an error so the caller assumes a review is owed", bad)
		}
	}
}

func TestCommentsAndBlankLines(t *testing.T) {
	f, err := Parse([]byte("\r\n# a comment\n  \n/a/ @alice # why\r\n/a/b/\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !f.Owned("a/x") || f.Owned("a/b/x") {
		t.Errorf("a/x owned=%v a/b/x owned=%v; want true, false", f.Owned("a/x"), f.Owned("a/b/x"))
	}
}

func TestRootSlashCoversEverything(t *testing.T) {
	f, err := Parse([]byte("/ @alice\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !f.Owned("deep/a/b.txt") || !f.Owned("top.txt") {
		t.Error(`"/" should cover every path`)
	}
}

// TestWhereTheReadingsDifferAPathIsOwned: a path owned under either
// reading of a pattern is owned, so an ownerless line never unowns more
// than both readings agree on.
func TestWhereTheReadingsDifferAPathIsOwned(t *testing.T) {
	for _, c := range []struct {
		file, path string
	}{
		{"/docs/ @alice\n/docs/*\n", "docs/sub/a.md"}, // strict: /docs/* leaves sub/ to /docs/
		{"*.js @alice\n", "lib/foo.js/index.ts"},      // loose: a directory named like the pattern
		{"/foo* @alice\n", "foobar/x.go"},             // loose
	} {
		f, err := Parse([]byte(c.file))
		if err != nil {
			t.Fatal(err)
		}
		if !f.Owned(c.path) {
			t.Errorf("%q: %s should be owned under one reading", c.file, c.path)
		}
	}
	// an ownerless line both readings apply still unowns
	f, _ := Parse([]byte("/foo/ @alice\n/foo/**\n"))
	if f.Owned("foo/a.go") {
		t.Error("/foo/** unowns foo/a.go under both readings")
	}
}

func TestParseRefusesWhatItCantTell(t *testing.T) {
	for name, data := range map[string]string{
		"a byte-order mark": "\ufeff* @alice\n",
		"a dot segment":     "* @alice\n./src/ @bob\n",
		"a dot-dot segment": "* @alice\n/a/../b @bob\n",
		"no rules at all":   "# nothing here\n\n",
		"an empty file":     "",
	} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%s: Parse succeeded; want an error so the caller assumes a review is owed", name)
		}
	}
}
