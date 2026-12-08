package glyphs

import "sort"

// Test-only helpers: production code never calls these.

// Names lists every glyph name, sorted. All three sets define the same
// names.
func Names() []string {
	out := make([]string, 0, len(nerd))
	for n := range nerd {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
