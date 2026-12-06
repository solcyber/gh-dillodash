package config

import "testing"

func TestSubduedKeyAndFlag(t *testing.T) {
	if mustParse(t, minimal).Display.Subdued {
		t.Error("off by default")
	}
	if !mustParse(t, minimal+"[display]\nsubdued = true\n").Display.Subdued {
		t.Error("subdued = true")
	}
	c, err := Parse([]byte(minimal+"[display]\nsubdued = false\n"), "t", Overrides{Subdued: true})
	if err != nil || !c.Display.Subdued {
		t.Errorf("--subdued beats the file: %v %v", c.Display.Subdued, err)
	}
	if _, err := parse(t, minimal+"[display]\nsubdued = \"yes\"\n"); err == nil {
		t.Error("a string is refused")
	}
}
