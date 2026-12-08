package canvas

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestRenderWrappedMatchesRender: writing runs between a Wrapper's codes
// gives the same frame as rendering each run, with styles the wrapper
// declines, a tab in a run, wide glyphs, raw cells and the selection
// and band backgrounds.
func TestRenderWrappedMatchesRender(t *testing.T) {
	r := func(s, style string, extra text.Attr, sel, band bool) string {
		if strings.Contains(s, "\t") || style == "slow" {
			return "{" + strings.ReplaceAll(s, "\t", "    ") + "}"
		}
		pre, post, _ := wrap(style, extra, sel, band)
		return pre + s + post
	}
	c := New(30, 6)
	c.PutStr(0, 0, "plain ─── rule", "rule")
	c.PutStr(0, 15, "slow run", "slow")
	c.PutSegs(1, 2, []text.Seg{text.S("日本語", "wide"), {Text: "bold", Style: "x", Extra: text.Bold}}, 0, true, false)
	c.PutSegs(2, 0, []text.Seg{text.S("band ▐chip▌", "chip")}, 20, false, true)
	c.PutRaw(3, 4, "▀", "\x1b[38;2;1;2;3m")
	c.PutRaw(3, 5, "▀", "\x1b[38;2;1;2;3m")
	c.PutStr(4, 1, "a", "tabbed")
	c.cells[4][2] = cell{g: "\t", width: 1, style: "tabbed"} // a tab only a test could put in a cell
	c.PutStr(5, 28, "end", "x")
	if got, want := c.RenderWrapped(r, wrap), c.Render(r); got != want {
		t.Fatalf("wrapped:\n%q\nper run:\n%q", got, want)
	}
	if got, want := c.RenderWrapped(r, nil), c.Render(r); got != want {
		t.Fatalf("nil wrapper:\n%q\nper run:\n%q", got, want)
	}
}

func wrap(style string, extra text.Attr, sel, band bool) (pre, post string, ok bool) {
	if style == "slow" {
		return "", "", false
	}
	pre = "<" + style
	if extra != 0 {
		pre += "+b"
	}
	if sel {
		pre += "+sel"
	}
	if band {
		pre += "+band"
	}
	return pre + ">", "</>", true
}
