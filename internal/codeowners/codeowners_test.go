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
		{"docs/* @alice", "docs/build-app/troubleshooting.md", false},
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
