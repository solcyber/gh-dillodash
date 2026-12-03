package theme

import (
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestRenderRunMatchesRender: the cached wrapper gives byte for byte what
// rendering the run through lipgloss gives, for every style, selection,
// band, extra attribute and tier, on text with spaces, wide glyphs and
// punctuation.
func TestRenderRunMatchesRender(t *testing.T) {
	samples := []string{"a", "  two  spaces ", "#123 ▐chip▌ — émoji 🚀 wide 漢字", "x", "tab\there"}
	extras := []text.Attr{0, text.Bold, text.Underline, text.Reverse, text.Bold | text.Underline}
	for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.NoTTY} {
		Setup(p, false)
		for _, name := range append(Names(), "cap:chip.await", "no-such-style") {
			for _, sel := range []bool{false, true} {
				for _, band := range []bool{false, true} {
					for _, ex := range extras {
						for _, s := range samples {
							want := Render([]text.Seg{{Text: s, Style: name, Extra: ex}}, sel, band)
							if got := RenderRun(s, name, ex, sel, band); got != want {
								t.Fatalf("%v %q sel=%v band=%v extra=%v %q:\n got %q\nwant %q", p, name, sel, band, ex, s, got, want)
							}
						}
					}
				}
			}
		}
	}
	Setup(colorprofile.NoTTY, false)
}
