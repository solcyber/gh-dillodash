package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/hygiene"
)

// The fixtures are built at run time, so the tree's own hygiene test and
// the secret scanners never see a structural shape in this file.
var (
	decisionRef = "AD" + "R 0042"                         // a decision-record number
	tokenShape  = "gh" + "p_" + strings.Repeat("a1B2", 9) // a classic token
)

const (
	testKey  = "fixture-key"
	listTerm = "zorblax" // a made-up private term, listed under testKey
)

// scan runs the command as CI does: env set, stdin piped, the status and
// both outputs back.
func scan(t *testing.T, stdin string, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv(hygiene.KeyEnv, "")
	t.Setenv(hygiene.RequiredEnv, "")
	for k, v := range env {
		t.Setenv(k, v)
	}
	was := denylist
	denylist = func() []string { return []string{hygiene.Hash(hygiene.Key(testKey), listTerm)} }
	t.Cleanup(func() { denylist = was })
	var out, errb bytes.Buffer
	code := run(append([]string{"scan"}, args...), strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

var keyed = map[string]string{hygiene.KeyEnv: testKey, hygiene.RequiredEnv: "1"}

func TestCleanTextExitsZero(t *testing.T) {
	code, out, errs := scan(t, "widen the deploy role for acme/infra\n", nil, "-name", "PR title")
	if code != 0 || out != "" {
		t.Errorf("clean: exit %d, out %q", code, out)
	}
	if !strings.Contains(errs, "structural checks only") {
		t.Errorf("without a key it says what it skipped: %q", errs)
	}
	if code, out, errs = scan(t, "alice and bob\n", keyed); code != 0 || out != "" || errs != "" {
		t.Errorf("clean with the key: exit %d, out %q, err %q", code, out, errs)
	}
}

func TestStructuralHitExitsOne(t *testing.T) {
	in := "fine\nsee " + decisionRef + "\nand " + tokenShape + "\n"
	code, out, _ := scan(t, in, nil, "-name", "PR body")
	if code != 1 {
		t.Fatalf("exit %d, want 1: %q", code, out)
	}
	if !strings.Contains(out, "PR body:2: matches") || !strings.Contains(out, "PR body:3: matches") || !strings.Contains(out, "2 hit(s); write it in the fictional vocabulary") {
		t.Errorf("out %q", out)
	}
	if strings.Contains(out, tokenShape) || strings.Contains(out, "0042") {
		t.Errorf("the report repeats the text: %q", out)
	}
}

func TestKeyedHitExitsOneAndNeverPrintsTheTerm(t *testing.T) {
	hash := hygiene.Hash(hygiene.Key(testKey), listTerm)
	code, out, _ := scan(t, "a note\nship it to Zorblax today\n", keyed, "-name", "commit messages")
	if code != 1 {
		t.Fatalf("exit %d, want 1: %q", code, out)
	}
	if !strings.Contains(out, "commit messages:2: private term (hash "+hash[:12]+"…)") {
		t.Errorf("out %q", out)
	}
	if strings.Contains(strings.ToLower(out), listTerm) {
		t.Errorf("the report names the term: %q", out)
	}
}

// -quiet is for public logs: a count per source, no line, no hash.
func TestQuietReportsCountsOnly(t *testing.T) {
	hash := hygiene.Hash(hygiene.Key(testKey), listTerm)
	code, out, _ := scan(t, "zorblax\n"+decisionRef+"\n", keyed, "-quiet", "-name", "PR body")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if out != "PR body: 2 hit(s)\n2 hit(s); write it in the fictional vocabulary (see CONTRIBUTING)\n" {
		t.Errorf("out %q", out)
	}
	if strings.Contains(out, hash[:12]) || strings.Contains(out, ":1:") {
		t.Errorf("quiet leaked a hash or a line: %q", out)
	}
}

// -trailers blanks GitHub's noreply identity trailers before the keyed
// scan; the same login in the message itself still counts.
func TestTrailersSkipsIdentityTrailers(t *testing.T) {
	msg := "fix the window\n\nCo-authored-by: zorblax <12345+zorblax@users.noreply.github.com>\n\n"
	if code, out, _ := scan(t, msg, keyed); code != 1 {
		t.Errorf("without -trailers the trailer is scanned: exit %d %q", code, out)
	}
	if code, out, _ := scan(t, msg, keyed, "-trailers"); code != 0 {
		t.Errorf("-trailers: exit %d %q", code, out)
	}
	prose := "thanks zorblax\n\n" + msg
	if code, out, _ := scan(t, prose, keyed, "-trailers"); code != 1 || !strings.Contains(out, "stdin:1: private term") {
		t.Errorf("-trailers still scans the prose: exit %d %q", code, out)
	}
}

func TestMissingRequiredKeyExitsTwo(t *testing.T) {
	code, out, errs := scan(t, "clean\n", map[string]string{hygiene.RequiredEnv: "1"})
	if code != 2 || out != "" || !strings.Contains(errs, hygiene.KeyEnv+" is not set and "+hygiene.RequiredEnv+"=1") {
		t.Errorf("exit %d, out %q, err %q", code, out, errs)
	}
	// a blank key is no key
	if code, _, _ := scan(t, "clean\n", map[string]string{hygiene.KeyEnv: "  ", hygiene.RequiredEnv: "1"}); code != 2 {
		t.Errorf("a blank key: exit %d", code)
	}
}

func TestUsage(t *testing.T) {
	code, _, errs := scan(t, "", nil, "-nope")
	if code != 2 || !strings.Contains(errs, "flag provided but not defined: -nope") || !strings.Contains(errs, "Usage of scan:") {
		t.Errorf("an unknown flag: exit %d, err %q", code, errs)
	}
	if code, _, errs = scan(t, "", nil, "-h"); code != 0 || !strings.Contains(errs, "-trailers") {
		t.Errorf("-h: exit %d, err %q", code, errs)
	}
}

// Files named on the command line are scanned in order, stdin not at all;
// one that cannot be opened is an error, not a pass.
func TestFiles(t *testing.T) {
	dir := t.TempDir()
	clean, dirty := filepath.Join(dir, "title.txt"), filepath.Join(dir, "body.txt")
	if err := os.WriteFile(clean, []byte("acme/web-portal\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirty, []byte("one\ntwo "+decisionRef+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := scan(t, decisionRef, nil, clean, dirty)
	if code != 1 || !strings.Contains(out, dirty+":2: matches") || strings.Contains(out, "stdin") || strings.Contains(out, clean) {
		t.Errorf("exit %d, out %q", code, out)
	}
	code, _, errs := scan(t, "", nil, clean, filepath.Join(dir, "missing.txt"))
	if code != 2 || !strings.Contains(errs, "missing.txt") {
		t.Errorf("a missing file: exit %d, err %q", code, errs)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, os.ErrClosed }

func TestUnreadableStdinExitsTwo(t *testing.T) {
	t.Setenv(hygiene.KeyEnv, "")
	t.Setenv(hygiene.RequiredEnv, "")
	var out, errb bytes.Buffer
	if code := run([]string{"scan", "-name", "PR title"}, failingReader{}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "scan: PR title:") {
		t.Errorf("exit %d, err %q", code, errb.String())
	}
}
