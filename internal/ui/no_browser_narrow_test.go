package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestNoBrowserNoticeReadsOnANarrowLine: the status line shows a URL
// whole or not at all, so a notice that led with the URL read "…" alone
// on a narrow screen. It leads with what happened.
func TestNoBrowserNoticeReadsOnANarrowLine(t *testing.T) {
	msg := "no browser on this host to open the run; y copies the URL, e shows it whole: https://github.com/acme/infra/actions/runs/7101"
	out := text.SegsText(ellipStatus([]text.Seg{text.S(" "+msg, "toast.warn")}, 39))
	if !strings.Contains(out, "no browser on this host") {
		t.Errorf("at 40 columns the notice reads %q", out)
	}
}
