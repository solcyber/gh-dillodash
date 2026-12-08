package config

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzLoad: Load never panics on any file: bad TOML, wrong types and
// odd values are errors or warnings.
func FuzzLoad(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte(exampleTOML))
	for _, s := range []string{
		"[ui]\ntheme = 3\n",
		"[[repos]]\nname = \"acme/infra\"\n[[repos]]\nname = 7\n",
		"[maintenance_window]\ntimezone = \"Mars/Base\"\nstart = \"25:61\"\n",
		"a = [1, \"x\", {b = 2}]\n[a.b.c]\nd = 1979-05-27T07:32:00Z\n",
		"[\n",
		"\xff\xfe = 1",
	} {
		f.Add([]byte(s))
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(dir, "config.toml")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path, Overrides{})
		if err == nil && cfg == nil {
			t.Fatal("no config and no error")
		}
	})
}
