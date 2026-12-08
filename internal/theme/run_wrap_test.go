package theme

import (
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestRunWrapIsRenderRun: where RunWrap gives a style's codes, they are
// what RenderRun puts around a run without a tab.
func TestRunWrapIsRenderRun(t *testing.T) {
	t.Cleanup(func() { Setup(colorprofile.NoTTY, false) })
	for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.NoTTY} {
		Setup(p, false)
		for _, name := range append(Names(), "cap:chip.await", "no-such-style") {
			for _, ex := range []text.Attr{0, text.Bold, text.Underline | text.Reverse} {
				for _, sel := range []bool{false, true} {
					for _, band := range []bool{false, true} {
						pre, post, ok := RunWrap(name, ex, sel, band)
						if !ok {
							continue
						}
						for _, s := range []string{"a", " two  spaces ", "▐chip▌ 漢字"} {
							if got, want := pre+s+post, RenderRun(s, name, ex, sel, band); got != want {
								t.Fatalf("%v %q: wrapped %q, RenderRun %q", p, name, got, want)
							}
						}
					}
				}
			}
		}
	}
}
