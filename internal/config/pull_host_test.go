package config

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestStampRecordsTheHost: the stamp names the host a config was pulled
// from, and a stamp written before hosts were recorded still parses.
func TestStampRecordsTheHost(t *testing.T) {
	body := []byte("[reviews]\nrepos = [\"acme/infra\"]\n")
	src := Source{Repo: model.Repo{Owner: "acme", Name: "dillodash-config"}, Path: "config.toml",
		SHA: blobSHA(body), At: time.Date(2026, 11, 9, 15, 30, 0, 0, time.UTC), Host: "ghe.example.com"}
	out := Stamp(src, body)
	got, ok := ParseSource(out)
	if !ok || got.Host != "ghe.example.com" || got.Spec() != src.Spec() || got.SHA != src.SHA || !got.At.Equal(src.At) {
		t.Fatalf("ParseSource = %+v %v\n%s", got, ok, out)
	}
	if string(StripHeader(out)) != string(body) || Edited(out) {
		t.Errorf("body %q, edited %v", StripHeader(out), Edited(out))
	}
	old := "# dillodash: pulled from acme/dillodash-config:config.toml @ " + src.SHA + " on 2026-11-09T15:30:00Z\n" + headerHint + "\n" + string(body)
	got, ok = ParseSource([]byte(old))
	if !ok || got.Host != "" || got.Spec() != src.Spec() {
		t.Errorf("an old stamp: %+v %v", got, ok)
	}
	// the same file on another host is another source
	other := src
	other.Host = "github.com"
	if src.Same(other) || !src.Same(got) || !strings.HasPrefix(src.Where(), "ghe.example.com ") {
		t.Errorf("Same/Where: %v %v %q", src.Same(other), src.Same(got), src.Where())
	}
}
