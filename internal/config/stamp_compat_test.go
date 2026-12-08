package config

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestStampReadableByOlderReleases: releases before 2.19 read only
// "pulled from SPEC @ SHA on TIME" on the first line. A config pulled from
// github.com keeps exactly that line; another host adds " via HOST",
// which only newer releases read.
func TestStampReadableByOlderReleases(t *testing.T) {
	old := regexp.MustCompile(`^# dillodash: pulled from (\S+) @ ([0-9a-f]{7,40}) on (\S+)$`)
	src := Source{Repo: model.Repo{Owner: "acme", Name: "dillodash-config"}, Path: "config.toml",
		SHA: strings.Repeat("a", 40), At: time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)}
	for _, host := range []string{"", "github.com", "GitHub.com"} {
		src.Host = host
		first, _, _ := strings.Cut(string(Stamp(src, []byte("x = 1\n"))), "\n")
		if !old.MatchString(first) {
			t.Errorf("host %q: an older release cannot read %q", host, first)
		}
	}
	src.Host = "ghe.example.com"
	out := Stamp(src, []byte("x = 1\n"))
	if got, ok := ParseSource(out); !ok || got.Host != "ghe.example.com" {
		t.Errorf("another host round-trips: %+v %v", got, ok)
	}
}
