package markdown

import "github.com/solcyber/gh-dillodash/internal/text"

// Test-only helpers: production code never calls these.

// RenderTable lays out a GFM table (rows are its stripped source lines)
// as aligned columns: a bold header, a rule under it, and the vbar glyph
// between cells. Cells wider than their column word-wrap inside it, and
// then a faint rule separates the rows so wrapped lines stay with their
// row. Nothing is dropped: a table that cannot be laid out falls back to
// its source pipes.
func RenderTable(rows []string, width int) []text.Line {
	return renderTable(rows, width, nil)
}
