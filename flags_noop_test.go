package main

import (
	"strings"
	"testing"
)

// TestDemoRefusesFlagsItCannotUse: a demo runs on its own fixture,
// offline, so --config, --repo and --trace-requests are refused rather
// than silently dropped.
func TestDemoRefusesFlagsItCannotUse(t *testing.T) {
	for _, args := range [][]string{
		{"--demo", "--repo", "acme/infra"},
		{"--demo-night", "--config", "x.toml"},
		{"--demo-agent", "--trace-requests", "t.jsonl"},
	} {
		err := run(args)
		if exitCode(err) != 2 || !strings.Contains(err.Error(), "does not apply to a demo") {
			t.Errorf("%v: code=%d err=%v", args, exitCode(err), err)
		}
	}
}

// TestFlagsThatMeanNothingAreRefused: glyph-test prints every set, so it
// takes no --icons; font check only reads, so it takes no --force.
func TestFlagsThatMeanNothingAreRefused(t *testing.T) {
	for _, args := range [][]string{{"glyph-test", "--icons", "ascii"}, {"font", "check", "--force"}} {
		if err := run(args); exitCode(err) != 2 {
			t.Errorf("%v: code=%d err=%v", args, exitCode(err), err)
		}
	}
}
