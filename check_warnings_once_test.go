package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
)

// TestConfigCheckWarnsOnce: config check printed every config warning
// twice, on stderr as the config loaded and in the report.
func TestConfigCheckWarnsOnce(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache"),
		"XDG_DATA_HOME": filepath.Join(home, ".data"), "GH_CONFIG_DIR": filepath.Join(home, "gh"), "GH_DATA_DIR": filepath.Join(home, "ghdata"),
		"PATH": t.TempDir(), "GH_TOKEN": "", "GITHUB_TOKEN": "", "GH_ENTERPRISE_TOKEN": "", "GITHUB_ENTERPRISE_TOKEN": "", "GH_HOST": "",
		"DILLODASH_AUTO_UPDATE": "", "GH_PAGER": "", "PAGER": "",
	} {
		t.Setenv(k, v)
	}
	was := newClient
	newClient = func(ghapi.Options) (client, error) { return nil, &ghapi.NoTokenError{Host: "github.com"} }
	t.Cleanup(func() { newClient = was })
	path := filepath.Join(home, "config.toml")
	os.WriteFile(path, []byte("[reviews]\nrepos = [\"acme/infra\"]\n[display]\nbogus_key = 1\n"), 0o600)

	wasErr := os.Stderr
	r, w, _ := os.Pipe()
	os.Stderr = w
	done := make(chan string)
	go func() { var b bytes.Buffer; _, _ = io.Copy(&b, r); done <- b.String() }()
	stdout := capture(t, func() { _ = run([]string{"config", "check", "--config", path}) })
	os.Stderr = wasErr
	w.Close()
	stderr := <-done
	if n := strings.Count(stdout+stderr, "bogus_key"); n != 1 {
		t.Errorf("the warning is printed %d times\nstdout:\n%s\nstderr:\n%s", n, stdout, stderr)
	}
}
