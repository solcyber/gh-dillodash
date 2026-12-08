package markdown

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// FuzzRender: Render never panics, and no rendered line is wider than
// the width asked for (Wrap's floor of 8 cells is the narrowest asked).
func FuzzRender(f *testing.F) {
	for _, s := range []string{
		"",
		"# Title\n\nSome **bold** and `code` and [a link](https://example.com/x_(y)).",
		"```go\nx := 1\n```\n",
		"```html\n<!-- open\n```\npara\n<!-- " + "long comment text that goes past forty characters" + " -->",
		"```npm ci``` fails\n~~~ sh `x`\necho\n~~~",
		"| a | b |\n|-|:-:|\n| 1 | 2 |\n| alice | bob |",
		"> quote\n- item\n  - nested\n1. one\n---\n<details><summary>more</summary>\n</details>",
		"tab\there \x1b[31mred\x1b[0m क्ष 👨\u200d👩\u200d👧 🇺🇸 é 日本語",
		"\r\n\r\n````md\n```\n````\n",
		"<br>" + "<img src=\"https://example.com/a-very-long-image-url-that-does-not-fit.png\" alt=\"x\">",
	} {
		f.Add(s, 40, false)
		f.Add(s, 8, true)
	}
	f.Fuzz(func(t *testing.T, src string, width int, raw bool) {
		if width < 0 {
			width = -width
		}
		width = 8 + width%193
		for i, l := range Render(src, width, raw, nil) {
			if w := text.SegsWidth(l.Segs); w > width {
				t.Fatalf("line %d is %d cells, width %d: %q", i, w, width, l.Text())
			}
		}
	})
}
