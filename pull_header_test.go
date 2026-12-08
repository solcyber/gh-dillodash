package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
)

// TestPullOfAFileThatCarriesAHeader: an org repo whose config.toml was
// committed from an installed copy begins with a pulled-from header. The
// header is not installed, and a bare pull afterwards sees the file
// current (it read "edited", kept a .bak and reinstalled every time).
func TestPullOfAFileThatCarriesAHeader(t *testing.T) {
	gh := fake.New("alice")
	gh.FileData = map[string][]byte{"acme/dillodash-config:config.toml": []byte(
		"# dillodash: pulled from acme/web-portal:config.toml @ 0123456789abcdef0123456789abcdef01234567 on 2026-11-01T10:00:00Z\n" +
			"# refresh with: gh dillodash config pull\n" +
			"[reviews]\nrepos = [\"acme/infra\"]\n")}
	path := filepath.Join(t.TempDir(), "config.toml")
	var out bytes.Buffer
	ctx := context.Background()
	if err := pullConfig(ctx, gh, "acme/dillodash-config", path, false, &out); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Count(string(b), "# dillodash: pulled from") != 1 {
		t.Errorf("installed:\n%s", b)
	}
	for i := 0; i < 2; i++ {
		out.Reset()
		if err := pullConfig(ctx, gh, "", path, false, &out); err != nil || !strings.Contains(out.String(), "is current") {
			t.Errorf("bare pull %d: %v %s", i+1, err, out.String())
		}
	}
	if _, err := os.Stat(path + ".bak"); err == nil {
		t.Error("an unchanged config was backed up")
	}
}
