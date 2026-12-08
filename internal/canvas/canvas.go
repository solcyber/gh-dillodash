// Package canvas is a cell buffer the views paint into: Put draws styled
// segments at a row and column, overlays (wipes, confetti, the launch)
// paint over
// whatever is there, and Render turns the frame into one string for the
// terminal. Styles stay names until Render; the renderer is injected so
// this package knows nothing about colors.
package canvas

import (
	"bytes"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// Renderer styles one run of text. sel marks the selected row, band a
// code block: both change the background.
type Renderer func(s string, style string, extra text.Attr, sel, band bool) string

// Wrapper is a Renderer's escape codes around any run of plain text in
// one style: where ok, the Renderer gives pre+s+post for every s without
// a tab. RenderWrapped writes them around the cells as they are, with no
// string built per run; where not ok it calls the Renderer.
type Wrapper func(style string, extra text.Attr, sel, band bool) (pre, post string, ok bool)

// RawFilter, when set, rewrites each literal SGR prefix (a raw cell's
// exact colors) as Render writes it: subdued mode's grayscale. Set it
// from the UI goroutine only, between frames.
var RawFilter func(sgr string) string

type cell struct {
	g     string // grapheme; "" for the continuation cell of a wide one
	width int    // 1 or 2; 0 for a continuation cell
	style string
	extra text.Attr
	sel   bool
	band  bool
	// raw, when set, is a complete SGR prefix the cell renders with
	// instead of a named style (the Amos sprite's exact colors).
	raw string
}

// PutRaw paints one cell with a literal SGR prefix (e.g. a 24-bit
// foreground and background) instead of a named style. Wide glyphs are
// not supported here: glyph must be one cell wide.
func (c *Canvas) PutRaw(y, x int, glyph, sgr string) {
	if y < 0 || y >= c.H || x < 0 || x >= c.W {
		return
	}
	if x+1 < c.W && c.cells[y][x+1].width == 0 && c.cells[y][x].width == 2 {
		c.cells[y][x+1] = cell{g: " ", width: 1, style: "text"}
	}
	if x > 0 && c.cells[y][x].width == 0 && c.cells[y][x-1].width == 2 {
		c.cells[y][x-1] = cell{g: " ", width: 1, style: "text"}
	}
	c.cells[y][x] = cell{g: glyph, width: 1, raw: sgr}
}

// Dim turns rows y0..y1 (inclusive) into a quiet backdrop for what is
// drawn over them next (a menu, the help): every cell keeps its glyph in
// style, with the selection and band backgrounds and any raw color
// dropped, so the box reads as the only thing in front.
func (c *Canvas) Dim(y0, y1 int, style string) {
	for y := max(0, y0); y <= y1 && y < c.H; y++ {
		for x := range c.cells[y] {
			ce := &c.cells[y][x]
			ce.style, ce.extra, ce.sel, ce.band = style, 0, false, false
			if ce.raw != "" {
				ce.raw, ce.g = "", " "
			}
		}
	}
}

// Canvas is a W x H grid of cells.
type Canvas struct {
	W, H  int
	cells [][]cell
	// Record, when set, receives every Put as (y, x, text, style) so a
	// test can assert what was drawn where.
	Record *[]Put
	// size is the length of the last frame rendered: the next one is
	// about as long, so its buffer is grown to that once.
	size int
}

// Put is one recorded draw.
type Put struct {
	Y, X  int
	Text  string
	Style string
}

// New makes a blank canvas: every cell a space in the "text" style.
func New(w, h int) *Canvas {
	c := &Canvas{W: w, H: h}
	c.cells = make([][]cell, h)
	for y := range c.cells {
		c.cells[y] = make([]cell, w)
		for x := range c.cells[y] {
			c.cells[y][x] = cell{g: " ", width: 1, style: "text"}
		}
	}
	return c
}

// Clear resets every cell.
func (c *Canvas) Clear() {
	for y := range c.cells {
		for x := range c.cells[y] {
			c.cells[y][x] = cell{g: " ", width: 1, style: "text"}
		}
	}
}

// PutSegs draws segments from column x of row y, clipped at column right
// (right <= 0 means the canvas edge). sel and band apply to every cell.
// Returns the column reached.
func (c *Canvas) PutSegs(y, x int, segs []text.Seg, right int, sel, band bool) int {
	if y < 0 || y >= c.H {
		return x
	}
	limit := c.W
	if right > 0 && right < limit {
		limit = right
	}
	for _, seg := range segs {
		if x >= limit {
			break
		}
		t := text.Clip(text.Clean(seg.Text), limit-x)
		if t == "" {
			continue
		}
		if c.Record != nil {
			*c.Record = append(*c.Record, Put{y, x, t, seg.Style})
		}
		x = c.putRun(y, x, t, seg.Style, seg.Extra, sel, band)
	}
	return x
}

// Put draws segments at (y, x) clipped at the canvas edge.
func (c *Canvas) Put(y, x int, segs ...text.Seg) int {
	return c.PutSegs(y, x, segs, 0, false, false)
}

// PutStr draws one styled string.
func (c *Canvas) PutStr(y, x int, s, style string) int {
	return c.PutSegs(y, x, []text.Seg{{Text: s, Style: style}}, 0, false, false)
}

func (c *Canvas) putRun(y, x int, s, style string, extra text.Attr, sel, band bool) int {
	if text.Punct != nil {
		s = text.Punct.Replace(s)
	}
	if x < 0 {
		// skip the part left of the canvas
		skip := -x
		cut := 0
		for rest := s; rest != "" && skip > 0; {
			var gs string
			gs, rest = text.NextCluster(rest)
			skip -= text.Width(gs)
			cut += len(gs)
		}
		s = s[cut:]
		x = 0
		if skip < 0 { // a wide glyph straddled the edge: blank its tail
			c.cells[y][0] = cell{g: " ", width: 1, style: style, sel: sel, band: band}
			x = 1
		}
	}
	raw, isRaw := strings.CutPrefix(style, text.RawPrefix)
	for rest := s; rest != ""; {
		var gs string
		gs, rest = text.NextCluster(rest)
		w := text.Width(gs)
		if w == 0 {
			// a combining mark on its own: attach to the previous cell
			if x > 0 && c.cells[y][x-1].width > 0 {
				c.cells[y][x-1].g += gs
			}
			continue
		}
		if x+w > c.W {
			break
		}
		// a wide glyph written over the second half of another wide one:
		// blank the orphaned first half
		if x > 0 && c.cells[y][x].width == 0 && c.cells[y][x-1].width == 2 {
			c.cells[y][x-1] = cell{g: " ", width: 1, style: c.cells[y][x-1].style, sel: c.cells[y][x-1].sel, band: c.cells[y][x-1].band}
		}
		c.cells[y][x] = cell{g: gs, width: w, style: style, extra: extra, sel: sel, band: band}
		if isRaw && w == 1 {
			c.cells[y][x] = cell{g: gs, width: 1, raw: raw}
		}
		if w == 2 {
			c.cells[y][x+1] = cell{width: 0, style: style, extra: extra, sel: sel, band: band}
		}
		x += w
		// a narrow glyph written over the first half of a wide one: blank
		// the orphaned second half
		if x < c.W && c.cells[y][x].width == 0 {
			c.cells[y][x] = cell{g: " ", width: 1, style: style, sel: sel, band: band}
		}
	}
	return x
}

// Fill paints columns [x0, x1) of row y with the style's background.
func (c *Canvas) Fill(y, x0, x1 int, style string, sel, band bool) {
	if x1 > x0 {
		c.PutSegs(y, x0, []text.Seg{{Text: strings.Repeat(" ", x1-x0), Style: style}}, x1, sel, band)
	}
}

// Text returns the plain text of row y (for tests).
func (c *Canvas) Text(y int) string {
	if y < 0 || y >= c.H {
		return ""
	}
	var b strings.Builder
	for _, ce := range c.cells[y] {
		b.WriteString(ce.g)
	}
	return b.String()
}

// Lines returns every row's plain text (for tests).
func (c *Canvas) Lines() []string {
	out := make([]string, c.H)
	for y := range out {
		out[y] = c.Text(y)
	}
	return out
}

// StyleAt returns the style name of a cell (for tests).
func (c *Canvas) StyleAt(y, x int) string {
	if y < 0 || y >= c.H || x < 0 || x >= c.W {
		return ""
	}
	return c.cells[y][x].style
}

// Render turns the frame into terminal text: rows joined by newlines,
// each row a sequence of styled runs. Runs of cells sharing a style are
// rendered together so the output stays small.
func (c *Canvas) Render(r Renderer) string { return c.RenderWrapped(r, nil) }

// RenderWrapped is Render, writing a run's cells between the escape
// codes wrap gives for its style where it gives them (see Wrapper), and
// through r where not (or when wrap is nil). The text is the same.
func (c *Canvas) RenderWrapped(r Renderer, wrap Wrapper) string {
	var b strings.Builder
	b.Grow(max(c.W*c.H*2, c.size+c.size/8)) // a little past the last frame: one byte more is no doubling copy
	run := make([]byte, 0, 256)
	for y := 0; y < c.H; y++ {
		if y > 0 {
			b.WriteByte('\n')
		}
		row := c.cells[y]
		run = run[:0]
		var cur cell
		have := false
		flush := func() {
			if len(run) == 0 {
				return
			}
			if wrap != nil {
				if pre, post, ok := wrap(cur.style, cur.extra, cur.sel, cur.band); ok && bytes.IndexByte(run, '\t') < 0 {
					b.WriteString(pre)
					b.Write(run)
					b.WriteString(post)
					run = run[:0]
					return
				}
			}
			b.WriteString(r(string(run), cur.style, cur.extra, cur.sel, cur.band))
			run = run[:0]
		}
		for x := 0; x < c.W; x++ {
			ce := row[x]
			if ce.width == 0 {
				continue
			}
			if ce.raw != "" {
				flush()
				have = false
				// a run of cells sharing one literal SGR (a wall, a sky)
				// is written once, not once per cell
				b.WriteString("\x1b[0m")
				if RawFilter != nil {
					b.WriteString(RawFilter(ce.raw))
				} else {
					b.WriteString(ce.raw)
				}
				b.WriteString(ce.g)
				for x+1 < c.W && row[x+1].raw == ce.raw && row[x+1].width == 1 {
					x++
					b.WriteString(row[x].g)
				}
				b.WriteString("\x1b[0m")
				continue
			}
			if !have || ce.style != cur.style || ce.extra != cur.extra || ce.sel != cur.sel || ce.band != cur.band {
				flush()
				cur, have = ce, true
			}
			run = append(run, ce.g...)
		}
		flush()
	}
	c.size = b.Len()
	return b.String()
}

// Blit copies src onto c with src's top-left at (y, x), clipped at c's
// edges: every cell, its style, colors and selection included, so a
// frame drawn on a smaller canvas lands whole inside a bigger one. A
// wide glyph cut by the right edge becomes a space.
func (c *Canvas) Blit(src *Canvas, y, x int) {
	for sy := 0; sy < src.H; sy++ {
		dy := y + sy
		if dy < 0 || dy >= c.H {
			continue
		}
		// a wide glyph of c's straddling either edge loses its other half
		if x > 0 && x < c.W && c.cells[dy][x-1].width == 2 {
			c.cells[dy][x-1] = cell{g: " ", width: 1, style: "text"}
		}
		if r := x + src.W; r > 0 && r < c.W && c.cells[dy][r].width == 0 {
			c.cells[dy][r] = cell{g: " ", width: 1, style: "text"}
		}
		for sx := 0; sx < src.W; sx++ {
			dx := x + sx
			if dx < 0 || dx >= c.W {
				continue
			}
			ce := src.cells[sy][sx]
			switch {
			case ce.width == 2 && (dx+1 >= c.W || sx+1 >= src.W):
				ce = cell{g: " ", width: 1, style: ce.style, sel: ce.sel, band: ce.band}
			case ce.width == 0 && dx == 0:
				ce = cell{g: " ", width: 1, style: ce.style, sel: ce.sel, band: ce.band}
			}
			c.cells[dy][dx] = ce
		}
	}
}

// Blank reports whether (y, x) is an empty cell of the plain text
// style: no glyph, no background, nothing a decoration drawn there
// would hide.
func (c *Canvas) Blank(y, x int) bool {
	if y < 0 || y >= c.H || x < 0 || x >= c.W {
		return false
	}
	ce := c.cells[y][x]
	return ce.g == " " && ce.width == 1 && ce.raw == "" && !ce.sel && !ce.band && ce.extra == 0 && (ce.style == "text" || ce.style == "")
}

// CellInfo is one cell as Walk reports it.
type CellInfo struct {
	Glyph string
	Width int // 1 or 2; continuation cells are not reported
	Style string
	Extra text.Attr
	Sel   bool
	Band  bool
	Raw   string // a literal SGR prefix instead of a named style, or ""
}

// Walk calls fn for every cell (left to right, top to bottom), skipping
// the continuation half of wide glyphs. Renderers that are not terminals
// (an image) use it.
func (c *Canvas) Walk(fn func(y, x int, cell CellInfo)) {
	for y := 0; y < c.H; y++ {
		for x := 0; x < c.W; x++ {
			ce := c.cells[y][x]
			if ce.width == 0 {
				continue
			}
			fn(y, x, CellInfo{Glyph: ce.g, Width: ce.width, Style: ce.style, Extra: ce.extra, Sel: ce.sel, Band: ce.band, Raw: ce.raw})
		}
	}
}
