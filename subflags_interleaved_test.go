package main

import (
	"flag"
	"testing"
)

// TestSubcommandWordsBetweenFlags: the word may sit between flags
// (config pull --host H acme/x --force), and "--" ends the flags.
func TestSubcommandWordsBetweenFlags(t *testing.T) {
	var host string
	var force bool
	define := func(fs *flag.FlagSet) {
		fs.StringVar(&host, "host", "", "")
		fs.BoolVar(&force, "force", false, "")
	}
	for _, args := range [][]string{
		{"--host", "ghe.example.com", "acme/x", "--force"},
		{"--force", "acme/x", "--host=ghe.example.com"},
		{"--host", "ghe.example.com", "--force", "--", "acme/x"},
	} {
		host, force = "", false
		words, err := subFlagsArgs("config pull", args, 1, define)
		if err != nil || len(words) != 1 || words[0] != "acme/x" || !force || host != "ghe.example.com" {
			t.Errorf("%q: words %q force %v host %q err %v", args, words, force, host, err)
		}
	}
	if words, err := subFlagsArgs("config pull", []string{"--force", "--", "--odd"}, 1, define); err != nil || len(words) != 1 || words[0] != "--odd" {
		t.Errorf(`after "--": %q %v`, words, err)
	}
	if _, err := subFlagsArgs("config pull", []string{"acme/x", "--force", "acme/y"}, 1, define); err == nil {
		t.Error("a second word between flags is still an error")
	}
}
