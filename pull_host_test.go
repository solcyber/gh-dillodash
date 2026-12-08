package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
)

// TestBarePullUsesTheRecordedHost: a config pulled with --host from a
// GitHub Enterprise Server is refreshed from that host by a bare pull,
// not from $GH_HOST or gh's default.
func TestBarePullUsesTheRecordedHost(t *testing.T) {
	ghe := fake.New("alice")
	ghe.HostName = "ghe.example.com"
	ghe.FileData = map[string][]byte{"acme/dillodash-config:config.toml": []byte("[reviews]\nrepos = [\"acme/infra\"]\n")}
	var hosts []string
	was := newClient
	newClient = func(o ghapi.Options) (client, error) {
		hosts = append(hosts, o.Host)
		if o.Host == "ghe.example.com" {
			return ghe, nil
		}
		return fake.New("alice"), nil // github.com, which has no such file
	}
	t.Cleanup(func() { newClient = was })
	t.Setenv("GH_HOST", "")
	path := filepath.Join(t.TempDir(), "config.toml")
	capture(t, func() {
		if err := run([]string{"config", "pull", "--host", "ghe.example.com", "acme/dillodash-config", "--config", path}); err != nil {
			t.Fatal(err)
		}
	})
	data, _ := os.ReadFile(path)
	if src, ok := config.ParseSource(data); !ok || src.Host != "ghe.example.com" {
		t.Fatalf("the stamp records no host:\n%s", data)
	}
	out := capture(t, func() {
		if err := run([]string{"config", "pull", "--config", path}); err != nil {
			t.Errorf("bare pull: %v", err)
		}
	})
	if len(hosts) != 2 || hosts[1] != "ghe.example.com" || !strings.Contains(out, "is current") {
		t.Errorf("bare pull asked %q: %s", hosts, out)
	}
}

// TestPullRefusesASwitchOfHost: the same repo name on another host is
// another source, which needs --force like a switch of repo.
func TestPullRefusesASwitchOfHost(t *testing.T) {
	ghe := fake.New("alice")
	ghe.HostName = "ghe.example.com"
	dotcom := fake.New("alice")
	for _, gh := range []*fake.Client{ghe, dotcom} {
		gh.FileData = map[string][]byte{"acme/dillodash-config:config.toml": []byte("[reviews]\nrepos = [\"acme/infra\"]\n")}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	var out bytes.Buffer
	if err := pullConfig(context.Background(), ghe, "acme/dillodash-config", path, false, &out); err != nil {
		t.Fatal(err)
	}
	err := pullConfig(context.Background(), dotcom, "acme/dillodash-config", path, false, &out)
	if err == nil || exitCode(err) != 2 || !strings.Contains(err.Error(), "ghe.example.com acme/dillodash-config:config.toml") {
		t.Errorf("host switch without --force: %v", err)
	}
}
