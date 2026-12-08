package text

import "unicode/utf8"

// Runs builds a row of segments a piece at a time, merging each piece
// into the last segment while the style holds (the first piece of a run
// keeps its Extra). The segments are the same as appending to the last
// one's Text, but a run of many pieces costs one string, not one per
// piece: a rule or a bar drawn cell by cell grew quadratically.
type Runs struct {
	segs []Seg
	buf  []byte
	cur  Seg
	n    int // pieces in the open run; 0 when none is open
}

// Add appends s in style.
func (r *Runs) Add(s, style string) { r.AddSeg(Seg{Text: s, Style: style}) }

// AddRune appends one rune in style.
func (r *Runs) AddRune(ch rune, style string) {
	if r.n > 0 && style == r.cur.Style {
		r.grow()
		r.buf = utf8.AppendRune(r.buf, ch)
		return
	}
	r.AddSeg(Seg{Text: string(ch), Style: style})
}

// AddSeg appends a segment: merged into the open run when it has the
// same style, else starting a run of its own.
func (r *Runs) AddSeg(s Seg) {
	if r.n > 0 && s.Style == r.cur.Style {
		r.grow()
		r.buf = append(r.buf, s.Text...)
		return
	}
	r.flush()
	r.cur, r.n = s, 1
}

// grow moves the open run into buf for its second piece on.
func (r *Runs) grow() {
	if r.n == 1 {
		r.buf = append(r.buf[:0], r.cur.Text...)
	}
	r.n++
}

func (r *Runs) flush() {
	if r.n == 0 {
		return
	}
	if r.n > 1 {
		r.cur.Text = string(r.buf)
	}
	r.segs = append(r.segs, r.cur)
	r.n = 0
}

// Segs ends the row: the segments built (nil for none).
func (r *Runs) Segs() []Seg {
	r.flush()
	return r.segs
}
