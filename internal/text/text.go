// Package text holds the cell-width aware string helpers and the segment
// model every view draws with: a Seg is a run of text in one named style,
// a Line is a row of segments. Widths are terminal cells, never bytes or
// runes, so CJK, emoji and Nerd Font glyphs line up.
package text

import (
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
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
	// ColCut marks a title its row cut to fit (TitleSeg): the grid may cut
	// it further, never a title shown whole.
	ColCut
)

// Cols is every column mark.
const Cols = ColChip | ColWho | ColTitle | ColCut

// TitleSeg is a row's title in room cells, in style, marked as the title
// column, and as cut (ColCut) when it did not fit whole.
func TitleSeg(title string, room int, style string) Seg {
	seg := Mark(S(Ellip(title, room), style), ColTitle)
	if Width(title) > room {
		seg.Extra |= ColCut
	}
	return seg
}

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
	return (r <= 0x08) || (r >= 0x0b && r <= 0x1f) || (r >= 0x7f && r <= 0x9f) || isBidiOverride(r)
}

// isBidiOverride reports the bidirectional embeddings, overrides and
// isolates (U+202A–U+202E, U+2066–U+2069) and the line and paragraph
// separators (U+2028, U+2029): in a title from GitHub they would reorder
// or break what the terminal shows around them ("Trojan Source"), so
// they are drawn as controls are. The plain marks (LRM, RLM, ALM) stay:
// right-to-left text uses them, and they reorder nothing past a neighbor.
func isBidiOverride(r rune) bool {
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x2028 || r == 0x2029
}

// Clean makes text display-safe: tabs expanded to 8, newlines flattened
// to spaces, every other control character shown as a middle dot (or "?"
// in ASCII-only mode, where typographic characters are transliterated and
// anything else non-ASCII becomes "?"), invalid UTF-8 as U+FFFD. Width,
// Clip and the rest measure text as Clean leaves it, which is how the
// canvas draws it.
func Clean(s string) string {
	if !needsClean(s) {
		return s
	}
	return clean(s)
}

// clean is Clean for text needsClean flagged.
func clean(s string) string {
	var b strings.Builder
	col := 0
	for rest := s; rest != ""; {
		var c string
		c, rest = NextCluster(rest)
		t := cleanCluster(c, col)
		b.WriteString(t)
		col += cleanWidth(t)
	}
	return b.String()
}

// needsClean reports whether Clean would change s.
func needsClean(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b == 0x7f {
			return true
		}
		if b < 0x80 {
			continue
		}
		if ASCIIOnly {
			return true
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && n == 1) || isCtrl(r) {
			return true
		}
		i += n - 1
	}
	return false
}

// cleanCluster is one grapheme cluster as Clean writes it, col cells into
// the text (a tab runs to the next multiple of 8).
func cleanCluster(c string, col int) string {
	switch c {
	case "\t":
		return strings.Repeat(" ", 8-col%8)
	case "\n", "\r\n":
		return " "
	}
	if !needsClean(c) {
		return c
	}
	var b strings.Builder
	for _, r := range c {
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
			b.WriteRune(r) // an invalid byte ranges as, and writes, U+FFFD
		}
	}
	return b.String()
}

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
	w, _ := runeFacts(r)
	return w
}

// runeCache holds what runeFacts works out, direct-mapped by the rune's
// low bits: no lock and no allocation per lookup (a sync.Map boxes the
// rune every time), and a collision only costs working it out again.
// A slot is the rune<<8 | width<<2 | alone<<1 | 1.
var runeCache [1 << 12]atomic.Uint64

// runeFacts is the cells r takes as ansi.StringWidth measures it on its
// own, and whether r is "alone": a grapheme cluster of its own beside
// printable ASCII and every other alone rune, so a string of only those
// is one cluster per rune and its width the sum of theirs. Box drawing,
// blocks, arrows, most symbols and letters are alone; a combining mark,
// a joiner, a prepended mark, a regional indicator and the Hangul jamo
// are not (each joins "a", or itself, into one cluster: UAX #29 never
// joins two runes that pass both probes, except through a rune that
// fails one).
func runeFacts(r rune) (w int, alone bool) {
	if !utf8.ValidRune(r) {
		r = utf8.RuneError // string(r) is U+FFFD
	}
	slot := &runeCache[uint32(r)%uint32(len(runeCache))]
	if v := slot.Load(); v&1 != 0 && rune(v>>8) == r {
		return int(v >> 2 & 7), v&2 != 0
	}
	c := string(r)
	w = ansi.StringWidth(c)
	alone = r >= 0x80 && clusters("a"+c+"a") == 3 && clusters(c+c) == 2
	if w >= 0 && w <= 7 {
		v := uint64(r)<<8 | uint64(w)<<2 | 1
		if alone {
			v |= 2
		}
		slot.Store(v)
	}
	return w, alone
}

// clusters counts s's grapheme clusters as uax29 finds them.
func clusters(s string) int {
	n := 0
	for it := graphemes.FromString(s); it.Next(); {
		n++
	}
	return n
}

// plainWidth is Width for s when Clean leaves s as it is and every rune
// of it is a cluster of its own (printable ASCII, alone runes): the sum
// of the runes' widths, with no segmenting. ok is false for any other s,
// which takes the slow path.
func plainWidth(s string) (w int, ok bool) {
	for i := 0; i < len(s); {
		if b := s[i]; b < 0x80 {
			if b < 0x20 || b == 0x7f {
				return 0, false
			}
			w++
			i++
			continue
		}
		if ASCIIOnly {
			return 0, false
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && n == 1) || isCtrl(r) {
			return 0, false
		}
		rw, alone := runeFacts(r)
		if !alone {
			return 0, false
		}
		w += rw
		i += n
	}
	return w, true
}

// plainRune is the length and width of s's first rune when that rune is
// a cluster of its own, as plainWidth counts them, and Clean leaves it
// as it is; n is 0 otherwise. The rune after it must be ASCII or alone
// too, or it might join the first.
func plainRune(s string) (n, w int) {
	if b := s[0]; b < 0x80 {
		if b < 0x20 || b == 0x7f {
			return 0, 0
		}
		n, w = 1, 1
	} else {
		if ASCIIOnly {
			return 0, 0
		}
		r, size := utf8.DecodeRuneInString(s)
		if (r == utf8.RuneError && size == 1) || isCtrl(r) {
			return 0, 0
		}
		rw, alone := runeFacts(r)
		if !alone {
			return 0, 0
		}
		n, w = size, rw
	}
	if n == len(s) || s[n] < 0x80 {
		return n, w
	}
	r, size := utf8.DecodeRuneInString(s[n:])
	if r == utf8.RuneError && size == 1 {
		return 0, 0
	}
	if _, alone := runeFacts(r); !alone {
		return 0, 0
	}
	return n, w
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// Width is the number of terminal cells s occupies as the canvas draws
// it: after Clean, so a tab counts to its tab stop and a control character
// as its one-cell dot.
func Width(s string) int {
	if w, ok := plainWidth(s); ok {
		return w
	}
	if needsClean(s) {
		s = clean(s)
	}
	return cleanWidth(s)
}

// cleanWidth is Width for text Clean leaves alone.
func cleanWidth(s string) int {
	if w, ok := plainWidth(s); ok {
		return w
	}
	return ansi.StringWidth(s)
}

// Clip is the longest prefix of s that fits in cols cells as drawn (see
// Width), cutting on grapheme boundaries so a wide character never
// straddles the edge.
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
	// the plain runes up front cut and measure one rune at a time
	used, end := 0, 0
	for end < len(s) {
		n, w := plainRune(s[end:])
		if n == 0 {
			break
		}
		if used+w > cols {
			return s[:end]
		}
		used += w
		end += n
	}
	if end == len(s) {
		return s
	}
	// the rest a cluster at a time; the plain prefix ends on a cluster
	// boundary and Clean leaves it alone
	dirty := needsClean(s[end:])
	for rest := s[end:]; rest != ""; {
		var c string
		c, rest = NextCluster(rest)
		var w int
		if dirty {
			w = cleanWidth(cleanCluster(c, used))
		} else {
			w = clusterWidth(c)
		}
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
// cluster uax29 finds, the segmenter ansi.StringWidth measures with, so a
// cut and a width always agree on where a cluster ends. An invalid byte
// is a cluster of its own (uax29 would run a cluster on through a
// truncated sequence to the end).
func NextCluster(s string) (cluster, rest string) {
	if s[0] < 0x80 && (len(s) == 1 || s[1] < 0x80) && s[0] != '\r' {
		return s[:1], s[1:]
	}
	if n, _ := plainRune(s); n > 0 {
		return s[:n], s[n:]
	}
	c := graphemes.FromString(s).First()
	if !utf8.ValidString(c) {
		n := 0
		for n < len(c) {
			r, size := utf8.DecodeRuneInString(c[n:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			n += size
		}
		c = c[:max(n, 1)]
	}
	return c, s[len(c):]
}

// clusterWidth is one grapheme cluster's cells.
func clusterWidth(c string) int {
	if len(c) == 1 && c[0] >= 0x20 && c[0] <= 0x7e {
		return 1
	}
	if r, n := utf8.DecodeRuneInString(c); n == len(c) && r >= 0x80 && (r != utf8.RuneError || n > 1) {
		w, _ := runeFacts(r) // one rune: string(r) is c
		return w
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
// The result is cleaned: a tab's stop moves with where the text starts.
func EllipLeft(s string, cols int) string {
	s = Clean(s)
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
	if s == "" {
		return ""
	}
	c, _ := NextCluster(s)
	return c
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
// opens and closes on a "cap:" segment) shows whole or not at all: a cut
// that falls inside one drops it, and the ellipsis follows what came
// before it.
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
	switch {
	case open >= 0: // the cut falls inside a chip: it goes whole
		out = out[:open]
	case isCap(segs[i].Style): // a left cap with no room for its label
	default:
		out = append(out, ClipSegs(segs[i:], room-used)...)
	}
	return append(out, Seg{Text: more, Style: lastStyle(out)})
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
	w := Width(s)
	if w >= cols {
		return s
	}
	out := s + strings.Repeat(" ", cols-w)
	if !isASCII(s) {
		// a prepended mark (U+0605) ending s joins the first space into
		// its cluster: one cell short
		out += strings.Repeat(" ", cols-Width(out))
	}
	return out
}

// Count is n of a noun: "1 run", "3 runs" (a plain s plural).
func Count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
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
			cuts[min(max(sp.Start, s0), s1)] = true
			cuts[min(max(sp.End, s0), s1)] = true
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

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j-1] > a[j]; j-- {
			a[j-1], a[j] = a[j], a[j-1]
		}
	}
}
