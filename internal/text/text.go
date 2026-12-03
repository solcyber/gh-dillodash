// Package text holds the cell-width aware string helpers and the segment
// model every view draws with: a Seg is a run of text in one named style,
// a Line is a row of segments. Widths are terminal cells, never bytes or
// runes, so CJK, emoji and Nerd Font glyphs line up.
package text

import (
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// Attr is an extra attribute overlaid on a segment's style (search hits).
type Attr uint8

const (
	Bold Attr = 1 << iota
	Underline
	Reverse
	// The column marks: a list row marks where its chip, its author and
	// its title start, and the list lines each up across a section's
	// rows (one grid per section). They draw nothing.
	ColChip
	ColWho
	ColTitle
)

// Cols is every column mark.
const Cols = ColChip | ColWho | ColTitle

// Mark is seg marked as the start of column a.
func Mark(seg Seg, a Attr) Seg {
	seg.Extra |= a
	return seg
}

// MarkFirst marks the first of segs (a chip's left cap) as the start of
// column a; segs is changed in place and returned.
func MarkFirst(segs []Seg, a Attr) []Seg {
	if len(segs) > 0 {
		segs[0].Extra |= a
	}
	return segs
}

// ColAt is the cell column where the first segment marked a starts, or
// -1, and that segment's index.
func ColAt(segs []Seg, a Attr) (x, i int) {
	for k, s := range segs {
		if s.Extra&a != 0 {
			return x, k
		}
		x += Width(s.Text)
	}
	return -1, -1
}

// Seg is a run of text drawn in the named style, with optional extra
// attributes. Style names are resolved by the theme package.
type Seg struct {
	Text  string
	Style string
	Extra Attr
}

// S is a one-line constructor for a segment.
func S(text, style string) Seg { return Seg{Text: text, Style: style} }

// RawPrefix marks a style that is a literal SGR sequence instead of a
// name: the canvas paints such a segment's cells in exactly those colors
// (the Amos sprite's own).
const RawPrefix = "raw:"

// Raw is a segment painted with a literal SGR sequence.
func Raw(text, sgr string) Seg { return Seg{Text: text, Style: RawPrefix + sgr} }

// Line is one rendered row: its segments, and whether it sits inside a
// code block (drawn on the band background).
type Line struct {
	Segs []Seg
	Band bool
}

// Text is the line's plain text.
func (l Line) Text() string {
	var b strings.Builder
	for _, s := range l.Segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

// ASCIIOnly is set when the terminal cannot show non-ASCII: Clean then
// transliterates the common typographic characters and replaces the rest.
var ASCIIOnly = false

// Ellipsis is the glyph Ellip appends; the glyphs package sets it per set.
var Ellipsis = "…"

// Punct, when set, rewrites the punctuation the active glyph set can't
// draw, one cell for one cell so no layout moves: the ascii set sets it
// (· and — become -). The canvas applies it to every run it paints.
var Punct *strings.Replacer

var asciiMap = map[rune]string{
	0xa0: " ", 0xb7: "-", 0x2014: "-", 0x2013: "-", 0x2212: "-",
	0x2026: "...", 0x2192: "->", 0x2190: "<-", 0x2018: "'",
	0x2019: "'", 0x201c: `"`, 0x201d: `"`, 0x2022: "*",
}

func isCtrl(r rune) bool {
	return (r <= 0x08) || (r >= 0x0b && r <= 0x1f) || (r >= 0x7f && r <= 0x9f)
}

// Clean makes text display-safe: tabs expanded to 8, newlines flattened
// to spaces, every other control character shown as a middle dot (or "?"
// in ASCII-only mode, where typographic characters are transliterated and
// anything else non-ASCII becomes "?").
func Clean(s string) string {
	if strings.ContainsRune(s, '\t') {
		s = expandTabs(s, 8)
	}
	if strings.ContainsRune(s, '\n') {
		s = strings.ReplaceAll(s, "\r\n", " ")
		s = strings.ReplaceAll(s, "\n", " ")
	}
	needs := false
	for _, r := range s {
		if isCtrl(r) || (ASCIIOnly && r > 0x7e) {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case isCtrl(r):
			if ASCIIOnly {
				b.WriteByte('?')
			} else {
				b.WriteRune('·')
			}
		case ASCIIOnly && r > 0x7e:
			if t, ok := asciiMap[r]; ok {
				b.WriteString(t)
			} else {
				b.WriteByte('?')
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func expandTabs(s string, n int) string {
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			pad := n - col%n
			b.WriteString(strings.Repeat(" ", pad))
			col += pad
			continue
		}
		b.WriteRune(r)
		if r == '\n' {
			col = 0
		} else {
			col += RuneWidth(r)
		}
	}
	return b.String()
}

var (
	widthCache sync.Map // rune -> int
)

// RuneWidth is the cells one rune takes: 2 for wide CJK and most emoji,
// 0 for combining marks and variation selectors, 1 for everything else
// including the private-use Nerd Font glyphs.
func RuneWidth(r rune) int {
	if r < 0x7f {
		if r < 0x20 {
			return 0
		}
		return 1
	}
	if w, ok := widthCache.Load(r); ok {
		return w.(int)
	}
	w := ansi.StringWidth(string(r))
	widthCache.Store(r, w)
	return w
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// Width is the number of terminal cells s occupies.
func Width(s string) int {
	if isASCII(s) {
		return len(s)
	}
	return ansi.StringWidth(s)
}

// Clip is the longest prefix of s that fits in cols cells, cutting on
// grapheme boundaries so a wide character never straddles the edge.
func Clip(s string, cols int) string {
	if cols <= 0 {
		return ""
	}
	if isASCII(s) {
		if len(s) <= cols {
			return s
		}
		return s[:cols]
	}
	used, end := 0, 0
	for rest := s; rest != ""; {
		var c string
		c, rest = NextCluster(rest)
		w := clusterWidth(c)
		if used+w > cols {
			return s[:end]
		}
		used += w
		end += len(c)
	}
	return s
}

// NextCluster splits s's first grapheme cluster off: one byte for plain
// ASCII not followed by a combining mark (most text on screen), else the
// cluster uniseg finds. Only the grapheme boundary is computed: the word,
// sentence and line states a full uniseg step adds were most of a
// frame's cost.
func NextCluster(s string) (cluster, rest string) {
	if s[0] < 0x80 && (len(s) == 1 || s[1] < 0x80) && s[0] != '\r' {
		return s[:1], s[1:]
	}
	c, rest, _, _ := uniseg.FirstGraphemeClusterInString(s, -1)
	return c, rest
}

// clusterWidth is one grapheme cluster's cells.
func clusterWidth(c string) int {
	if len(c) == 1 && c[0] >= 0x20 && c[0] <= 0x7e {
		return 1
	}
	return ansi.StringWidth(c)
}

// Ellip clips s to cols cells, ending in the ellipsis glyph when cut.
func Ellip(s string, cols int) string {
	if Width(s) <= cols {
		return s
	}
	more := Ellipsis
	if ASCIIOnly {
		more = "..."
	}
	mw := Width(more)
	if cols <= mw {
		return Clip(s, cols)
	}
	return Clip(s, cols-mw) + more
}

// EllipLeft clips s to cols cells from the left, so the END survives
// (a file's base name, a ref's last segment), with the ellipsis first.
func EllipLeft(s string, cols int) string {
	if Width(s) <= cols {
		return s
	}
	more := Ellipsis
	if ASCIIOnly {
		more = "..."
	}
	mw := Width(more)
	if cols <= mw {
		return clipLeft(s, cols)
	}
	return more + clipLeft(s, cols-mw)
}

// FirstGrapheme is s's first grapheme cluster ("" for "").
func FirstGrapheme(s string) string {
	g, _, _, _ := uniseg.FirstGraphemeClusterInString(s, -1)
	return g
}

// clipLeft keeps the last cols cells of s, whole graphemes only.
func clipLeft(s string, cols int) string {
	if cols <= 0 {
		return ""
	}
	if isASCII(s) {
		if len(s) <= cols {
			return s
		}
		return s[len(s)-cols:]
	}
	var starts []int
	var widths []int
	for at, rest := 0, s; rest != ""; {
		var c string
		c, rest = NextCluster(rest)
		starts = append(starts, at)
		widths = append(widths, clusterWidth(c))
		at += len(c)
	}
	used := 0
	for i := len(starts) - 1; i >= 0; i-- {
		if used+widths[i] > cols {
			if i == len(starts)-1 {
				return "" // the last grapheme alone is wider than cols
			}
			return s[starts[i+1]:]
		}
		used += widths[i]
	}
	return s
}

// EllipSegs clips segments to width cells and, when something was cut,
// ends them in the ellipsis so the cut is visible. A chip (a run that
// opens and closes on a "cap:" segment) keeps both edges: its label is
// cut inside them ("▐needs app…▌"), or the chip goes whole when not even
// a few cells of its label fit.
func EllipSegs(segs []Seg, width int) []Seg {
	if SegsWidth(segs) <= width {
		return segs
	}
	more := ellipsis()
	mw := Width(more)
	if width <= mw {
		return ClipSegs(segs, width)
	}
	room := width - mw
	var out []Seg
	used, i := 0, 0
	open := -1 // the index in out of an open chip's left cap
	for ; i < len(segs); i++ {
		w := Width(segs[i].Text)
		if used+w > room {
			break
		}
		if isCap(segs[i].Style) {
			if open >= 0 && out[open].Style == segs[i].Style {
				open = -1
			} else if open < 0 {
				open = len(out)
			}
		}
		out = append(out, segs[i])
		used += w
	}
	// out is segs[:i]: the indexes agree
	if open >= 0 {
		return ellipChip(segs, open, width, more) // the cut falls inside a chip
	}
	if isCap(segs[i].Style) {
		// a left cap with no room for its label: the chip goes whole
		return append(out, Seg{Text: more, Style: lastStyle(out)})
	}
	out = append(out, ClipSegs(segs[i:], room-used)...)
	return append(out, Seg{Text: more, Style: lastStyle(out)})
}

// ellipChip is segs up to the chip whose left cap is segs[start], then
// that chip cut inside its caps to end within width; or, when its label
// would keep fewer than three cells, the segments before it and the
// ellipsis.
func ellipChip(segs []Seg, start, width int, more string) []Seg {
	kept := append([]Seg(nil), segs[:start]...)
	end := start + 1
	for end < len(segs) && segs[end].Style != segs[start].Style {
		end++
	}
	left := segs[start]
	rw := 0
	if end < len(segs) {
		rw = Width(segs[end].Text)
	}
	avail := width - SegsWidth(kept) - Width(left.Text) - rw - Width(more)
	if avail < 3 {
		return append(kept, Seg{Text: more, Style: lastStyle(kept)})
	}
	body := ClipSegs(segs[start+1:min(end, len(segs))], avail)
	out := append(kept, left)
	out = append(out, body...)
	style := left.Style[len(capPrefix):]
	if len(body) > 0 {
		style = body[len(body)-1].Style
	}
	out = append(out, Seg{Text: more, Style: style})
	if end < len(segs) {
		out = append(out, segs[end])
	}
	return out
}

// capPrefix marks a chip's edge segment (scenes.Chip).
const capPrefix = "cap:"

func isCap(style string) bool { return strings.HasPrefix(style, capPrefix) }

func lastStyle(segs []Seg) string {
	if len(segs) > 0 {
		return segs[len(segs)-1].Style
	}
	return "text"
}

func ellipsis() string {
	if ASCIIOnly {
		return "..."
	}
	return Ellipsis
}

// Fields splits a row of segments into its fields: a field starts at a
// segment whose text begins with two spaces (the gap the rows put
// between their parts), so "  #20", "  attending: @alice" and a chip
// led by its "  " gap are each one.
func Fields(segs []Seg) [][]Seg {
	var out [][]Seg
	for _, s := range segs {
		if len(out) == 0 || strings.HasPrefix(s.Text, "  ") {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], s)
	}
	return out
}

// FitFields joins the fields that fit in cols cells. Fields are in
// priority order, the most important first: whole fields go from the
// end until the rest fits, so a narrow row loses its least important
// parts and never a word's letters. The first field alone too wide is
// cut with EllipSegs.
func FitFields(fields [][]Seg, cols int) []Seg {
	n := len(fields)
	width := func(k int) int {
		w := 0
		for _, f := range fields[:k] {
			w += SegsWidth(f)
		}
		return w
	}
	for n > 1 && width(n) > cols {
		n--
	}
	var out []Seg
	for _, f := range fields[:n] {
		out = append(out, f...)
	}
	return EllipSegs(out, cols)
}

// Pad clips s to cols cells and pads it with spaces to exactly cols.
func Pad(s string, cols int) string {
	s = Clip(s, cols)
	if w := Width(s); w < cols {
		return s + strings.Repeat(" ", cols-w)
	}
	return s
}

// OrQ is s, or "?" when it is empty: a login or a name GitHub left out.
func OrQ(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

// SegsWidth is the cells a run of segments occupies.
func SegsWidth(segs []Seg) int {
	n := 0
	for _, s := range segs {
		n += Width(s.Text)
	}
	return n
}

// SegsText joins the segments' text.
func SegsText(segs []Seg) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

// PadSegs returns the segments padded (or clipped) to exactly width cells.
func PadSegs(segs []Seg, width int) []Seg {
	out := make([]Seg, 0, len(segs)+1)
	used := 0
	for _, s := range segs {
		t := Clip(s.Text, width-used)
		if t == "" {
			continue
		}
		out = append(out, Seg{Text: t, Style: s.Style, Extra: s.Extra})
		used += Width(t)
	}
	if used < width {
		out = append(out, Seg{Text: strings.Repeat(" ", width-used), Style: "text"})
	}
	return out
}

// ClipSegs returns the segments clipped (never padded) to width cells.
func ClipSegs(segs []Seg, width int) []Seg {
	out := make([]Seg, 0, len(segs))
	used := 0
	for _, s := range segs {
		t := Clip(s.Text, width-used)
		if t == "" {
			break
		}
		out = append(out, Seg{Text: t, Style: s.Style, Extra: s.Extra})
		used += Width(t)
	}
	return out
}

// Span marks a search hit in character (rune) offsets of a line's text;
// Current is the hit the cursor is on.
type Span struct {
	Start, End int
	Current    bool
}

// OverlayHits splits segments at the span edges and marks the pieces: the
// current hit reversed+bold, the others underlined+bold. Never a colored
// background, which the theme reserves for "destroy".
func OverlayHits(segs []Seg, spans []Span) []Seg {
	if len(spans) == 0 {
		return segs
	}
	var out []Seg
	pos := 0
	for _, seg := range segs {
		runes := []rune(seg.Text)
		s0, s1 := pos, pos+len(runes)
		cuts := map[int]bool{s0: true, s1: true}
		for _, sp := range spans {
			cuts[clamp(sp.Start, s0, s1)] = true
			cuts[clamp(sp.End, s0, s1)] = true
		}
		points := make([]int, 0, len(cuts))
		for c := range cuts {
			points = append(points, c)
		}
		sortInts(points)
		for i := 0; i+1 < len(points); i++ {
			a, b := points[i], points[i+1]
			extra := seg.Extra
			for _, sp := range spans {
				if sp.Start <= a && b <= sp.End {
					if sp.Current {
						extra |= Reverse | Bold
					} else {
						extra |= Underline | Bold
					}
				}
			}
			out = append(out, Seg{Text: string(runes[a-s0 : b-s0]), Style: seg.Style, Extra: extra})
		}
		pos = s1
	}
	return out
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j-1] > a[j]; j-- {
			a[j-1], a[j] = a[j], a[j-1]
		}
	}
}
