package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/canvas"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/widgets"
)

// subduedLiveMS is how often a subdued dashboard redraws while a row is
// live, so a rail's minute turns within seconds of its own edge.
const subduedLiveMS = 5000

// motionBefore is the motion mode subdued mode replaced, put back when
// it ends.
var motionBefore = "full"

// SetSubdued turns subdued mode on or off: no motion and no animation
// (motion off, every spinner on its first frame), grayscale (every color
// the gray of its luminance, the scenes' exact colors included), and
// every time on the screen to the minute, so an idle dashboard redraws
// once a minute. Off puts back the motion mode it replaced. The UI
// goroutine only (or before the program starts); only the flag itself
// (fx.Subdued, atomic) is read off it, by the times an action or the
// refresh worker formats.
func SetSubdued(on bool) {
	if on == fx.Subdued() {
		return
	}
	fx.SetSubdued(on)
	if on {
		motionBefore, fx.Motion = fx.Motion, "off"
		canvas.RawFilter = theme.GraySGR
	} else {
		fx.Motion = motionBefore
		canvas.RawFilter = nil
	}
	theme.SetGray(on)
	glyphs.SpinnerStill = on
}

// doSubdued is z: subdued mode on or off, in any view.
func doSubdued(m *Model, _ widgets.Key, _ int, _ *lockedApp) tea.Cmd {
	SetSubdued(!fx.Subdued())
	m.fx.StopAll()
	if fx.Subdued() {
		m.setStatus("subdued: still, gray, the clock to the minute — " + keymap.S(keymap.Subdued) + " for the full dashboard")
	} else {
		m.setStatus("subdued off — " + keymap.S(keymap.Subdued) + " subdues it again")
	}
	return m.retick()
}

// refreshWall is the header's last-refresh time: "15:04:05", or "15:04"
// in subdued mode.
func (m *Model) refreshWall() string {
	if fx.Subdued() && len(m.lastRefreshWall) == len("15:04:05") {
		return m.lastRefreshWall[:len("15:04")]
	}
	return m.lastRefreshWall
}

// colorsLegend is the help's colors line: gold, blue and gray, or in
// subdued mode the grays and what stands in for gold.
func (m *Model) colorsLegend(lbl text.Seg) []text.Seg {
	if fx.Subdued() && theme.Current() != theme.Mono {
		return []text.Seg{lbl, text.S("bold", "sum.attn"), text.S(" needs a look   ", "muted"), text.S("grays", "muted"), text.S(" everything else, by lightness (subdued: z for color)", "muted")}
	}
	return []text.Seg{lbl, text.S("gold", "sum.attn"), text.S(" needs a look   ", "muted"), text.S("blue", "sum.info"), text.S(" fine or done   ", "muted"), text.S("gray", "muted"), text.S(" everything else", "muted")}
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// waitText is a short wait as the screen shows it: "42s", or subdued its
// minutes rounded up, turning exactly when the idle loop wakes for them.
func waitText(d time.Duration) string {
	if fx.Subdued() {
		return fx.Countdown(d)
	}
	return fx.Secs(int(d.Seconds()))
}
