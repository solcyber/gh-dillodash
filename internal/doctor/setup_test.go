package doctor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
)

// TestNotSignedInIsSetup: a login that cannot be read is a sign-in
// problem (exit 2, as help says), not a failed probe.
func TestNotSignedInIsSetup(t *testing.T) {
	gh := fake.New("alice")
	gh.Fail = map[string]error{"whoami": &ghapi.Error{Status: 401, Message: "Bad credentials"}}
	out, err := reportWith(t, gh, cfgWith(infra))
	if !errors.Is(err, ErrSetup) || !errors.Is(err, ErrFailed) || !strings.Contains(out, "login: FAILED") {
		t.Errorf("err %v\n%s", err, out)
	}
	if _, err := report(t, "dependabot[bot]", "keyring", cfgWith(infra)); errors.Is(err, ErrSetup) {
		t.Error("a bot login is a failed check, not a sign-in problem")
	}
}

// TestStarterPlaceholderIsFlagged: config check right after config init
// tried acme/infra as a real repo; it names it as the placeholder to
// replace and does not probe it.
func TestStarterPlaceholderIsFlagged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(config.Example()), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	stubClient(t, fake.New("alice"))
	var out bytes.Buffer
	err = Run(context.Background(), &out, cfg, "test", nil)
	if !errors.Is(err, ErrSetup) {
		t.Errorf("err %v", err)
	}
	if !strings.Contains(out.String(), "acme/infra is the starter config's placeholder") || strings.Contains(out.String(), "repo acme/infra:") {
		t.Errorf("report:\n%s", out.String())
	}
}

// stubClient makes Run build gh instead of a client from the gh login.
func stubClient(t *testing.T, gh *fake.Client) {
	t.Helper()
	was := newClient
	newClient = func(ghapi.Options) (Client, error) { return gh, nil }
	t.Cleanup(func() { newClient = was })
}
