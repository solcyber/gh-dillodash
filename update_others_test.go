package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/selfupdate"
)

// TestUpdateOnACurrentBuildReplacesAStaleOne: the running gh extension
// is the latest release, a standalone binary on PATH is not; update
// replaces the binary (it said "already current" and left it).
func TestUpdateOnACurrentBuildReplacesAStaleOne(t *testing.T) {
	dir := t.TempDir()
	ext := filepath.Join(dir, "data", "extensions", "gh-dillodash", "gh-dillodash")
	bin := filepath.Join(dir, "bin", "dillodash")
	for _, p := range []string{ext, bin} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(ext, []byte("current"), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(ext), "manifest.yml"), []byte("tag: v1.5.4\n"), 0o600)
	os.WriteFile(bin, []byte("old"), 0o755)
	body := []byte("new")
	sum := sha256.Sum256(body)
	src := &fakeRelease{body: body, rel: &ghapi.Release{Tag: "v1.5.4",
		Assets: []ghapi.ReleaseAsset{{ID: 3, Name: selfupdate.AssetName("linux", "amd64"), Digest: "sha256:" + hex.EncodeToString(sum[:])}}}}
	find := selfupdate.FindOptions{Exe: ext, Running: "v1.5.4", DataDir: filepath.Join(dir, "data"), GOOS: "linux",
		Path: filepath.Dir(bin), Version: func(p string) (string, error) {
			if b, _ := os.ReadFile(p); string(b) == "new" {
				return "dillodash v1.5.4\n", nil
			}
			return "dillodash v1.5.2\n", nil
		}}
	u := &selfupdate.Updater{
		Checker:   &selfupdate.Checker{Src: src, Path: filepath.Join(dir, "cache.json"), Find: find},
		Installer: &selfupdate.Installer{DL: src, GOOS: "linux", GOARCH: "amd64", Find: find, Run: func(context.Context, []string) ([]byte, error) { return nil, nil }},
	}
	var out bytes.Buffer
	if err := runUpdate(context.Background(), u, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	s := out.String()
	for _, want := range []string{bin + " runs v1.5.2", "installed v1.5.4 over " + bin, "no restart needed"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if strings.Contains(s, "already current") {
		t.Errorf("said current with a stale install:\n%s", s)
	}
	if b, _ := os.ReadFile(bin); string(b) != "new" {
		t.Errorf("the stale binary was not replaced: %q", b)
	}
	if b, _ := os.ReadFile(ext); string(b) != "current" {
		t.Errorf("the current extension was replaced: %q", b)
	}
	// with nothing behind, it is current
	out.Reset()
	if err := runUpdate(context.Background(), u, &out); err != nil || !strings.Contains(out.String(), "already current") {
		t.Errorf("second run: %v\n%s", err, out.String())
	}
}
