package doctor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestSourceCheckAsksTheRecordedHost: a config pulled from a GitHub
// Enterprise Server is compared with its source there, not on the
// config's own host, and the advice is the bare pull, which reads the
// host from the stamp.
func TestSourceCheckAsksTheRecordedHost(t *testing.T) {
	ghe := fake.New("alice")
	ghe.HostName = "ghe.example.com"
	ghe.FileData = map[string][]byte{"acme/dillodash-config:config.toml": []byte("[reviews]\nrepos = [\"acme/web-portal\"]\n")}
	var asked []string
	was := newClient
	newClient = func(o ghapi.Options) (Client, error) { asked = append(asked, o.Host); return ghe, nil }
	t.Cleanup(func() { newClient = was })
	src := config.Source{Repo: model.Repo{Owner: "acme", Name: "dillodash-config"}, Path: "config.toml",
		SHA: strings.Repeat("a", 40), At: time.Now(), Host: "ghe.example.com"}
	var out strings.Builder
	sourceLine(context.Background(), &out, fake.New("alice"), src, "")
	if len(asked) != 1 || asked[0] != "ghe.example.com" {
		t.Errorf("asked %q", asked)
	}
	if want := "source: OUTDATED — ghe.example.com acme/dillodash-config has a newer config.toml; run: gh dillodash config pull\n"; !strings.Contains(out.String(), want) {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}
