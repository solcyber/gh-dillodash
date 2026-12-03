package config

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestFlagErrorsNameNoFile: a bad --icons was reported as
// "<config path>: --icons: ..."; the flag is the command line's, so its
// error names the flag alone. A key's error keeps the file.
func TestFlagErrorsNameNoFile(t *testing.T) {
	_, err := Parse([]byte("[reviews]\nrepos = [\"acme/infra\"]\n"), "/home/alice/.config/dillodash/config.toml", Overrides{Icons: "wat"})
	if err == nil || err.Error() != `--icons: "wat" is not one of nerd, unicode, ascii` {
		t.Errorf("flag error: %v", err)
	}
	_, err = Parse([]byte("[reviews]\nrepos = [\"acme/infra\"]\n[display]\nicons = \"wat\"\n"), "/home/alice/.config/dillodash/config.toml", Overrides{})
	if err == nil || !strings.HasPrefix(err.Error(), "/home/alice/.config/dillodash/config.toml: ") {
		t.Errorf("a key's error names the file: %v", err)
	}
	if CheckChoice("--motion", "", MotionChoices) != nil || CheckChoice("--motion", "off", MotionChoices) != nil {
		t.Error("unset and a choice are fine")
	}
}

// TestPlaceholdersAreTheStartersOnly: config init's acme/infra is a
// placeholder while the file still has the starter's repos line; the
// same repo named by hand is not.
func TestPlaceholdersAreTheStartersOnly(t *testing.T) {
	infra := model.Repo{Owner: "acme", Name: "infra"}
	if got := Placeholders([]byte(Example()), []model.Repo{infra}); len(got) != 1 || got[0] != "acme/infra" {
		t.Errorf("the starter: %v", got)
	}
	if got := Placeholders([]byte("[reviews]\nrepos = [\"acme/infra\"]\n"), []model.Repo{infra}); got != nil {
		t.Errorf("a hand-written config: %v", got)
	}
	web := model.Repo{Owner: "acme", Name: "web"}
	if got := Placeholders([]byte(Example()), []model.Repo{web}); got != nil {
		t.Errorf("--repo replaced it: %v", got)
	}
}
