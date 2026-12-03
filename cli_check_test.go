package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/doctor"
)

// TestDemoChecksItsFlags: --demo took --icons wat (and a bad --motion or
// --theme) and showed it back; it refuses them as the dashboard does,
// with exit 2, before it needs a terminal.
func TestDemoChecksItsFlags(t *testing.T) {
	for _, tc := range []struct{ args []string }{
		{[]string{"--demo", "--icons", "wat"}},
		{[]string{"--demo-night", "--motion", "slow"}},
		{[]string{"--demo-agent", "--theme", "neon"}},
	} {
		err := run(tc.args)
		if exitCode(err) != 2 || !strings.Contains(err.Error(), "is not one of") {
			t.Errorf("%v: code=%d err=%v", tc.args, exitCode(err), err)
		}
	}
}

// TestGlyphTestChecksIcons: glyph-test --icons wat printed a glyph table
// and exited 0; it exits 2 with the dashboard's message.
func TestGlyphTestChecksIcons(t *testing.T) {
	err := run([]string{"glyph-test", "--icons", "wat"})
	if exitCode(err) != 2 || err.Error() != `--icons: "wat" is not one of nerd, unicode, ascii` {
		t.Errorf("code=%d err=%v", exitCode(err), err)
	}
}

// TestFlagErrorsEchoWhatWasTyped: Go's flag package names "--bogus"
// "-bogus"; the message quotes it as typed.
func TestFlagErrorsEchoWhatWasTyped(t *testing.T) {
	for _, args := range [][]string{{"--bogus"}, {"--bogus=1"}, {"config", "init", "--bogus"}, {"glyph-test", "--bogus"}} {
		err := run(args)
		if exitCode(err) != 2 || !strings.Contains(err.Error(), "not defined: --bogus") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := run([]string{"-bogus"}); err == nil || !strings.Contains(err.Error(), "not defined: -bogus ") {
		t.Errorf("one dash typed, one dash said: %v", err)
	}
	if err := run([]string{"--refresh", "soon"}); err == nil || !strings.Contains(err.Error(), "for flag --refresh") {
		t.Errorf("a bad value: %v", err)
	}
}

// TestSubcommandHelpIsItsOwn: config check --help and config pull --help
// printed the global usage; each prints its own lines (and config check
// the dashboard flags it takes).
func TestSubcommandHelpIsItsOwn(t *testing.T) {
	check := capture(t, func() { _ = run([]string{"config", "check", "--help"}) })
	if !strings.Contains(check, "gh dillodash config check") || !strings.Contains(check, "--repo OWNER/NAME") || strings.Contains(check, "font install") {
		t.Errorf("config check --help:\n%s", check)
	}
	pull := capture(t, func() { _ = run([]string{"config", "pull", "--help"}) })
	if !strings.Contains(pull, "gh dillodash config pull") || strings.Contains(pull, "config check") || strings.Contains(pull, "flags:") {
		t.Errorf("config pull --help:\n%s", pull)
	}
	font := capture(t, func() { _ = run([]string{"font", "check", "--help"}) })
	if !strings.Contains(font, "font install|check") || strings.Contains(font, "glyph-test") {
		t.Errorf("font check --help:\n%s", font)
	}
}

// TestCheckSetupProblemsExit2: help says sign-in problems exit 2; config
// check exited 1 for them (and for the starter's placeholder repo).
func TestCheckSetupProblemsExit2(t *testing.T) {
	if !errors.Is(doctor.ErrSetup, doctor.ErrFailed) {
		t.Fatal("ErrSetup is a failed check too")
	}
	if code := exitCode(checkExit(doctor.ErrSetup)); code != 2 {
		t.Errorf("not signed in: exit %d", code)
	}
	if code := exitCode(checkExit(doctor.ErrFailed)); code != 1 {
		t.Errorf("a failed probe: exit %d", code)
	}
	if checkExit(nil) != nil {
		t.Error("a clean check is exit 0")
	}
}
