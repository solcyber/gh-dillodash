package amos

import "strings"

// Test-only helpers: production code never calls these.

// Plain renders the sprite without color, one character per cell: "#" for
// the outline, "o" for the shell, "." for the body, space for nothing.
// Real monochrome terminals get the line-art armadillo instead.
func Plain(o Options) []string {
	g := grid(o)
	a := o.art()
	out := make([]string, 0, (a.h+1)/2)
	for r := 0; r < a.h; r += 2 {
		var b strings.Builder
		for c := 0; c < a.w; c++ {
			v := g[r][c]
			if r+1 < len(g) && v == 0 {
				v = g[r+1][c]
			}
			switch {
			case v == 0:
				b.WriteByte(' ')
			case isDark(spritePalette[v]):
				b.WriteByte('#')
			case isLight(spritePalette[v]):
				b.WriteByte('.')
			default:
				b.WriteByte('o')
			}
		}
		out = append(out, b.String())
	}
	return out
}

func isDark(c RGB) bool { return int(c.R)+int(c.G)+int(c.B) < 3*96 }

func isLight(c RGB) bool { return int(c.R)+int(c.G)+int(c.B) > 3*230 }
