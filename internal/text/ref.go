package text

import "strings"

// EllipRef clips a reference such as "repo#N" or "repo:env" to cols
// cells from the middle: the part from its first '#' or ':' (a repo name
// holds neither) survives whole and the repo before it ends on the
// ellipsis ("web-po…#91"). A part too long to leave the repo a cell (a
// long environment name) is clipped itself instead, after the whole
// repo, while 4 cells of it fit ("infra:production-e…"); else EllipLeft.
func EllipRef(s string, cols int) string {
	if Width(s) <= cols {
		return s
	}
	i := strings.IndexAny(s, "#:")
	if j := strings.LastIndex(s, " run "); i <= 0 && j > 0 {
		i = j // "repo run 412": the repo is cut, the run number kept
	}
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
		if rest := cols - Width(head); rest >= 4 {
			return head + Ellip(tail, rest)
		}
		return EllipLeft(s, cols)
	}
	return Clip(head, room) + more + tail
}
