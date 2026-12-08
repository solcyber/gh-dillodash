package markdown

import (
	"strings"
	"testing"
)

// TestTemplateCommentWithAFenceCollapses: a PR template's long comment
// that shows an example fence is one comment: it collapses, and the
// fence inside it is not code.
func TestTemplateCommentWithAFenceCollapses(t *testing.T) {
	src := "<!--\nDescribe the change. Example:\n```bash\nmake test\n```\nDelete this comment.\n-->\nThe real description."
	var b strings.Builder
	for _, l := range Render(src, 80, false, nil) {
		b.WriteString(l.Text() + "\n")
	}
	got := b.String()
	if strings.Contains(got, "make test") || strings.Contains(got, "Delete this comment") {
		t.Errorf("the comment was not collapsed:\n%s", got)
	}
	if !strings.Contains(got, "The real description.") {
		t.Errorf("the text after the comment is gone:\n%s", got)
	}
}
