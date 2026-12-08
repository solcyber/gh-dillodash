package theme

import (
	"sort"
	"strings"
)

// Test-only helpers: production code never calls these.

// Variants is every combination, base styles first: effects draw only on
// the plain background.
func Variants() []Variant {
	var out, fx []Variant
	for _, n := range Names() {
		if strings.HasPrefix(n, "fx.") {
			fx = append(fx, Variant{n, false, false})
			continue
		}
		for _, s := range []bool{false, true} {
			for _, b := range []bool{false, true} {
				out = append(out, Variant{n, s, b})
			}
		}
	}
	return append(out, fx...)
}

// Names lists every style name, sorted.
func Names() []string {
	out := make([]string, 0, len(Styles))
	for n := range Styles {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
