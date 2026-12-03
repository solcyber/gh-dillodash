package text

import "strings"

// EllipRef clips a reference such as "repo#N" or "repo:env" to cols
// cells from the middle: the part after its last '#' or ':' survives
// whole and the repo before it ends on the ellipsis ("web-po…#91"). With
// no room for the repo at all it falls back to EllipLeft.
func EllipRef(s string, cols int) string {
	if Width(s) <= cols {
		return s
	}
	i := strings.LastIndexAny(s, "#:")
	if i <= 0 {
		return EllipLeft(s, cols)
	}
	head, tail := s[:i], s[i:]
	more := Ellipsis
	if ASCIIOnly {
		more = "..."
	}
	room := cols - Width(tail) - Width(more)
	if room < 1 {
		return EllipLeft(s, cols)
	}
	return Clip(head, room) + more + tail
}
