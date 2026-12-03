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

// TestPlaceholderStillChecksTheSignIn: the placeholder check returned
// before the sign-in was read, so a new user fixed the repo only to
// learn on the next run that gh was not signed in. Both are reported in
// one run.
func TestPlaceholderStillChecksTheSignIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(config.Example()), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	run := func(gh *fake.Client) string {
		t.Helper()
		stubClient(t, gh)
		var out bytes.Buffer
		if err := Run(context.Background(), &out, cfg, "test", nil); !errors.Is(err, ErrSetup) {
			t.Errorf("err %v", err)
		}
		return out.String()
	}
	signedOut := fake.New("alice")
	signedOut.Fail = map[string]error{"whoami": &ghapi.Error{Status: 401, Message: "Bad credentials"}}
	out := run(signedOut)
	if !strings.Contains(out, "starter config's placeholder") || !strings.Contains(out, "login: FAILED") {
		t.Errorf("both problems, one run:\n%s", out)
	}
	if out := run(fake.New("alice")); !strings.Contains(out, "starter config's placeholder") || !strings.Contains(out, "login: alice") {
		t.Errorf("signed in, still the placeholder:\n%s", out)
	}
}
