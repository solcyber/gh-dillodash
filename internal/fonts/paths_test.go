package fonts

import "path/filepath"

// Test-only helpers: production code never calls these.

// Paths lists where the font files go on this OS: two per directory,
// Windows first on WSL. Best effort: a Windows directory that cannot be
// found is left out; Install and Check report the error.
func Paths(o Options) []string {
	if err := o.defaults(); err != nil {
		return nil
	}
	ts, err := targets(o)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range ts {
		for _, f := range Files() {
			out = append(out, filepath.Join(t.dir, f.Name))
		}
	}
	return out
}
