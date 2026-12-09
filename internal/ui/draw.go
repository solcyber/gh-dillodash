package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/canvas"
	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/markdown"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/widgets"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// draw paints one frame: the dashboard, or in the room (room.go) the
// room with the dashboard behind its glass. The launch goes over all of
// it, so a release's celebration fills the room too.
func (m *Model) draw(c *canvas.Canvas) {
	if !m.drawRoom(c) {
		m.drawFrame(c)
	}
	scenes.Launch(c, m.fx, c.H, c.W)
}

// drawFrame paints the dashboard onto c, whatever its size.
func (m *Model) drawFrame(c *canvas.Canvas) {
	h, w := c.H, c.W
	fx.Ambient = fx.Motion == "full" && fx.Now()-m.lastKey < fx.AmbientIdleSecs
	// mono has no color effects to tick for, only the empty list's walk
	m.ambient = fx.Ambient && (theme.Current() != theme.Mono || (m.view == ViewList && m.loaded && len(m.rows) == 0))
	// a spinner on the status line turns at the spinner's pace, not
	// the idle loop's
	m.animating = m.refreshing || (m.status != "" && m.statusKind == "spin")
	if _, splash := m.fx.Elapsed("splash"); splash {
		if scenes.Splash(c, m.fx, h, w, scenes.SplashInfo{ReposText: m.reposText(), Loaded: m.loaded, Failed: m.errText != ""}) {
			return
		}
		m.endSplash()
	}
	if m.drawn != m.view {
		depth := map[string]float64{ViewList: 0, ViewFortress: 0.5, ViewDetail: 1, ViewFiles: 2, ViewPatch: 3}
		if m.drawn != "" {
			dir := -1
			if depth[m.view] > depth[m.drawn] {
				dir = 1
			}
			m.fx.Start("wipe", 0.22, map[string]any{"dir": dir})
		}
		m.drawn = m.view
	}
	m.drawHeader(c, w)
	switch m.view {
	case ViewList:
		m.drawList(c, h, w)
	case ViewFortress:
		m.drawFortress(c, h, w)
	case ViewDetail:
		m.drawDetail(c, h, w)
	case ViewFiles:
		m.drawFiles(c, h, w)
	default:
		m.drawPatch(c, h, w)
	}
	if m.view != ViewFortress {
		m.drawSubheader(c, w)
	}
	scenes.Wipe(c, m.fx, h, w)
	m.drawStatus(c, h, w)
	m.drawKeys(c, h, w)
	// a box in front (the help, the last message, a menu) dims what is
	// behind it, so the list's fragments around it don't compete
	_, menu := m.modal.(*widgets.Pick)
	if m.overlay != "" || menu {
		c.Dim(0, h-1, "fx.k0")
	}
	switch m.overlay {
	case "help":
		m.drawHelp(c, h, w)
	case "message":
		m.drawMessage(c, h, w)
	}
	if m.modal != nil {
		m.modal.Draw(c, m.fx)
	}
	scenes.Confetti(c, m.fx, h, w)
}

// endSplash: the splash is over (time, data, a key, or no room): the
// list cascades in.
func (m *Model) endSplash() {
	m.fx.Stop("splash")
	if m.loaded {
		m.startCascade()
	}
}

func (m *Model) startCascade() {
	scenes.StartCascade(m.fx, len(m.rows))
}

// pl is a powerline separator: the left segment's color pointing into
// the right one's (a plain space below 256 colors).
func pl(style string) []text.Seg {
	g := " "
	if theme.Current() >= theme.Color256 && glyphs.G("pl") != "" {
		g = glyphs.G("pl")
	}
	return []text.Seg{text.S(g, style)}
}

// appNameSegs: "dillodash" in the header; a highlight runs through it
// while a refresh is in flight, and catches it now and then otherwise.
func (m *Model) appNameSegs(refreshing bool) []text.Seg {
	name := "dillodash"
	hi := -2
	if fx.Motion == "full" && theme.Current() != theme.Mono {
		if refreshing {
			hi = int(fx.Wave(0.9, 0)*float64(len(name)+3)) - 1
		} else if fx.Ambient {
			if p := fx.Wave(12.0, 0); p < 0.1 {
				hi = int(p/0.1*float64(len(name)+3)) - 1
			}
		}
	}
	if hi == -2 {
		return []text.Seg{text.S(name, "hdr.app")}
	}
	var segs []text.Seg
	for i, ch := range name {
		st := "hdr.app"
		if i == hi {
			st = "hdr.app.hi"
		}
		segs = append(segs, text.S(string(ch), st))
	}
	return segs
}

type part struct {
	prio int
	segs []text.Seg
}

// clockSegs is the header clock, "2026-11-03 04:12:33.45 UTC  23:12:33.45
// EST": hundredths with motion on while watched (liveClock), whole
// seconds on a still or unwatched dashboard.
//
// With motion on the clock keeps the hundredths' width while it shows
// whole seconds (each time is padded on its left by the three cells the
// hundredths took), so going idle or away never shifts the header.
func (m *Model) clockSegs() []text.Seg {
	live := m.liveClock()
	s := m.clockLoc.Dual(clock.Now(), live)
	if fx.Subdued() {
		s = m.clockLoc.DualMinutes(clock.Now())
	}
	utc, local, _ := strings.Cut(s, " UTC  ")
	j := strings.LastIndex(local, " ")
	pad := ""
	if !live && fx.Motion == "full" {
		pad = "   " // ".cc"
	}
	date, hms, _ := strings.Cut(utc, " ")
	return []text.Seg{
		text.S("  "+date+" "+pad+hms, "muted"), text.S(" UTC", "faint"),
		text.S("  "+pad+local[:j], "text"), text.S(local[j:], "faint"),
	}
}

// shortVersion is the header's version: a release as is; a build from
// source ("v1.13.1-0.20261117014045-0574812c56ee+dirty", Go's
// pseudo-version) as its base and "+dev", not 44 cells of it.
func shortVersion(v string) string {
	if i := strings.Index(v, "-0."); i > 0 {
		return v[:i] + "+dev"
	}
	return v
}

// meSegs is the list header's " as alice".
func (m *Model) meSegs() []text.Seg {
	return []text.Seg{text.S(" as ", "faint"), text.S(m.me, "author.me")}
}

// drawHeader: row 0, powerline style. Left: [ logo dillodash ][ repos ]
// as me (list view), or [ icon #N ] and the title (inside a PR). Right,
// by priority as the terminal narrows: a newer release (gold), the
// clock, the refresh state, the GraphQL budget meter, the draining
// countdown to the next refresh, and last the running version, which
// matters least while it is current.
func (m *Model) drawHeader(c *canvas.Canvas, w int) {
	refreshing := m.refreshing
	backoff := int(m.backoff.RateLimitWait(clock.Now()).Seconds())
	var parts []part
	if m.upd.Stale() { // gold, in every view: a newer release is out
		parts = append(parts, part{0, []text.Seg{text.S("  "+glyphs.Ico("warn")+m.ver+" → "+m.upd.Latest, "sum.attn")}})
	} else if m.detail == nil {
		parts = append(parts, part{5, []text.Seg{text.S("  "+shortVersion(m.ver), "build")}})
	}
	if m.clockLoc != nil {
		parts = append(parts, part{1, m.clockSegs()})
	}
	if refreshing {
		parts = append(parts, part{2, []text.Seg{text.S("  "+glyphs.SpinnerFrame()+" refreshing", "spin")}})
	} else if m.loaded {
		parts = append(parts, part{2, []text.Seg{text.S("  "+glyphs.Ico("sync")+m.refreshWall(), "muted")}})
	}
	if backoff > 0 {
		parts = append(parts, part{2, []text.Seg{text.S("  held "+waitText(m.backoff.RateLimitWait(clock.Now())), "budget.low")}})
	}
	if rate, which := m.budget(); rate != nil && rate.Limit > 0 {
		low := rate.Remaining < rate.Limit/5
		st, fill := "budget.ok", "meter.ok"
		if low {
			st, fill = "budget.low", "meter.short"
		}
		segs := []text.Seg{text.S("  "+glyphs.Ico("budget")+which+" ", st)}
		segs = append(segs, fx.MeterSegs(float64(rate.Remaining)/float64(rate.Limit), 5, fill, "meter.track")...)
		segs = append(segs, text.S(fmt.Sprintf(" %s/%s", commas(rate.Remaining), commas(rate.Limit)), st))
		parts = append(parts, part{3, segs})
	}
	if !refreshing && backoff <= 0 && m.loaded {
		left := max(0, int(m.nextRefreshAt-fx.Now()))
		shown := float64(left)
		if fx.Subdued() { // the meter steps with the minutes it shows
			shown = math.Ceil(shown/60) * 60
		}
		segs := []text.Seg{text.S("  next ", "faint")}
		segs = append(segs, fx.MeterSegs(min(1, shown/max(1, m.refreshEvery())), 5, "meter.ok", "meter.track")...)
		segs = append(segs, text.S(" "+fx.Countdown(time.Duration((m.nextRefreshAt-fx.Now())*float64(time.Second))), "faint"))
		parts = append(parts, part{4, segs})
	}
	logo := "hdr.logo.0"
	if fx.Ambient && theme.Current() >= theme.Color256 {
		logo = fx.Ramp("hdr.logo.", 3, fx.Tri(fx.Wave(3.0, 0)))
	}
	var left []text.Seg
	var minLeft int
	if m.detail != nil {
		kind := "pr"
		num := ""
		switch d := m.detail.(type) {
		case *model.Issue:
			kind = "issue"
			num = m.where(m.repoOf(d), d.Number) + " "
		case *model.PR:
			if d.IsDraft {
				kind = "draft"
			}
			if k, ok := m.detailIcon(); ok {
				kind = k
			}
			num = m.where(m.repoOf(d), d.Number) + " "
		}
		left = append([]text.Seg{text.S(" "+glyphs.Ico(kind), logo)}, m.profileSegs()...)
		left = append(left, text.S(num, "hdr.app"))
		left = append(left, pl("hdr.sep.app.k")...)
		left = append(left, text.S(" ", "text"))
		minLeft = text.SegsWidth(left) + 12
	} else {
		left = append([]text.Seg{text.S(" "+glyphs.Ico("logo"), logo)}, m.appNameSegs(refreshing)...)
		left = append(left, text.S(" ", "hdr.app"))
		if p := m.profileSegs(); len(p) > 0 {
			left = append(left, p...)
			left = append(left, text.S(" ", "hdr.app"))
		}
		left = append(left, pl("hdr.sep.app")...)
		left = append(left, text.S(" "+text.Ellip(m.reposText(), max(10, w/3))+" ", "hdr.repo"))
		left = append(left, pl("hdr.sep.repo")...)
		minLeft = text.SegsWidth(left)
	}
	// drop right-side parts, least important first, until the left fits
	keep := append([]part(nil), parts...)
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].prio < keep[j].prio })
	total := func() int {
		n := 0
		for _, p := range keep {
			n += text.SegsWidth(p.segs)
		}
		return n
	}
	for len(keep) > 0 && total()+minLeft+2 > w {
		keep = keep[:len(keep)-1]
	}
	// "as me" (the login every action posts as) outranks all but the
	// version: the clock, the refresh state and the meters go first
	meW := 0
	if m.detail == nil {
		meW = text.SegsWidth(m.meSegs())
	}
	for len(keep) > 0 && keep[len(keep)-1].prio > 0 && total()+minLeft+meW+2 > w {
		keep = keep[:len(keep)-1]
	}
	// display order: clock, refresh, budget, next, then the version last
	sort.SliceStable(keep, func(i, j int) bool {
		ai, aj := keep[i].prio == 0, keep[j].prio == 0
		if ai != aj {
			return !ai
		}
		return keep[i].prio < keep[j].prio
	})
	var right []text.Seg
	for _, p := range keep {
		right = append(right, p.segs...)
	}
	right = append(right, text.S(" ", "text"))
	rw := text.SegsWidth(right)
	avail := max(0, w-rw)
	if m.detail != nil {
		left = append(left, text.S(text.Ellip(m.detailTitle(), avail-text.SegsWidth(left)-1), "strong"))
	} else {
		me := m.meSegs()
		if text.SegsWidth(left)+text.SegsWidth(me) < avail {
			left = append(left, me...) // only whole: a dangling "as" read as a glitch
		}
	}
	c.PutSegs(0, 0, left, avail, false, false)
	c.PutSegs(0, max(0, w-rw), right, 0, false, false)
}

// profileSegs is the [display] profile badge, or nothing: which config
// this dashboard runs, for someone who runs more than one.
func (m *Model) profileSegs() []text.Seg {
	if m.cfg == nil || m.cfg.Display.Profile == "" {
		return nil
	}
	return []text.Seg{text.S(" "+m.cfg.Display.Profile+" ", "hdr.app.hi")}
}

// detailIcon lets a workflow override the header icon of the open PR
// (e.g. a release); it reads Row.Meta of the listed row.
func (m *Model) detailIcon() (string, bool) {
	if m.detailListed != nil {
		if k, ok := m.detailListed.Get("icon").(string); ok && k != "" {
			return k, true
		}
	}
	return "", false
}

func (m *Model) detailTitle() string {
	switch d := m.detail.(type) {
	case *model.PR:
		return d.Title
	case *model.Issue:
		return d.Title
	}
	return ""
}

func commas(n int) string {
	s := fmt.Sprint(n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	for i, ch := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, ch)
	}
	return string(out)
}

// drawSubheader: row 1, summary chips in the list, a breadcrumb inside a PR.
func (m *Model) drawSubheader(c *canvas.Canvas, w int) {
	var segs []text.Seg
	if m.view == ViewList {
		segs = m.summarySegs()
	} else {
		here := func(v string) string {
			if m.view == v {
				return "crumb.here"
			}
			return "crumb"
		}
		crumb := " " + glyphs.G("crumb") + " "
		segs = []text.Seg{text.S(" list", "crumb"), text.S(crumb, "crumb"), text.S(m.detailRef(), here(ViewDetail))}
		if m.view == ViewFiles || m.view == ViewPatch {
			segs = append(segs, text.S(crumb, "crumb"), text.S("files", here(ViewFiles)))
		}
		if m.view == ViewPatch && len(m.files) > 0 {
			room := max(8, w-text.SegsWidth(m.positionSegs())-2-text.SegsWidth(segs)-text.Width(crumb))
			segs = append(segs, text.S(crumb, "crumb"), text.S(text.EllipLeft(m.files[m.fileSel].Filename, room), "crumb.here"))
		}
		if m.view == ViewDetail && m.raw {
			segs = append(segs, text.S("   raw", "budget.low"))
		}
	}
	right := m.positionSegs()
	rw := text.SegsWidth(right)
	room := max(0, w-rw-2)
	if m.view == ViewList {
		segs = fitSummary(segs, room)
	}
	c.PutSegs(1, 0, segs, room, false, false)
	c.PutSegs(1, max(0, w-rw-1), right, 0, false, false)
}

// fitSummary fits the summary row in room: the items with nothing to
// count (all muted) go first, from the right, then whole items from the
// right, with an ellipsis for what no longer shows. The first item (what
// needs you) always stays.
func fitSummary(segs []text.Seg, room int) []text.Seg {
	if text.SegsWidth(segs) <= room {
		return segs
	}
	sepText := "  " + glyphs.G("sep") + "  "
	var items [][]text.Seg
	cur := []text.Seg{}
	for _, s := range segs {
		if s.Style == "rule" && s.Text == sepText {
			items = append(items, cur)
			cur = []text.Seg{}
			continue
		}
		cur = append(cur, s)
	}
	items = append(items, cur)
	quiet := func(it []text.Seg) bool {
		for _, s := range it {
			if s.Style != "sum.muted" && strings.TrimSpace(s.Text) != "" {
				return false
			}
		}
		return true
	}
	join := func(its [][]text.Seg) []text.Seg {
		var out []text.Seg
		for i, it := range its {
			if i > 0 {
				out = append(out, text.S(sepText, "rule"))
			}
			out = append(out, it...)
		}
		return out
	}
	for i := len(items) - 1; i > 0 && text.SegsWidth(join(items)) > room; i-- {
		if quiet(items[i]) {
			items = append(items[:i], items[i+1:]...)
		}
	}
	// then whole items from the right, never one cut mid-word, and a
	// mark that more is counted than shows
	more := text.S("  "+text.Ellipsis, "faint")
	dropped := false
	for len(items) > 1 && text.SegsWidth(join(items))+boolW(dropped, text.Width(more.Text)) > room {
		items, dropped = items[:len(items)-1], true
	}
	out := join(items)
	if dropped {
		out = append(out, more)
	}
	return text.EllipSegs(out, room)
}

// summarySegs: the list's summary row. Three counts in fixed words
// first, from the rows' turns: what is the viewer's move (gold, by
// kind), what runs (blue, the soonest landing), what waits on somebody
// else; then failing CI, the window's queue and the issues.
func (m *Model) summarySegs() []text.Seg {
	tc := m.countTurns()
	need := tc.you
	failing := 0
	for _, p := range m.allPRs {
		if c, ok := m.ciOf(p); ok && len(c.Failed) > 0 {
			failing++
		}
	}
	issues := m.issuesListed
	sep := text.S("  "+glyphs.G("sep")+"  ", "rule")
	attn := func(n int, yes string) string {
		if n > 0 {
			return yes
		}
		return "sum.muted"
	}
	youTxt := fmt.Sprintf(" %s%d on you", glyphs.Ico("shield"), need)
	if need > 0 {
		youTxt += ": " + tc.youText()
	}
	segs := []text.Seg{text.S(youTxt, attn(need, "sum.attn"))}
	if m.filter != "" {
		// right after the count, so a narrow row still shows the filter
		// is on (it would be the first thing clipped at the end)
		segs = append(segs, text.S("  ", "text"))
		segs = append(segs, scenes.Chip(glyphs.Ico("filter")+m.filter, "chip.filter")...)
	}
	if m.filter != "" {
		// the workflows count their whole sections; under a filter the
		// row count is the one number that is the filter's
		n := 0
		for _, r := range m.rows {
			if r.Kind != "header" && !pinned(r) { // a your-turn copy is the same row
				n++
			}
		}
		verb := " match"
		if n == 1 {
			verb = " matches"
		}
		return append(segs, sep, text.S(text.Count(n, "row")+verb, "sum.info"))
	}
	// a count of nothing is left out: the row says what there is
	var items [][]text.Seg
	if tc.running > 0 {
		items = append(items, []text.Seg{text.S(fmt.Sprintf("%s%d running%s", glyphs.Ico("sync"), tc.running, m.landsText(tc.eta)), "sum.info")})
	}
	if tc.failed > 0 {
		items = append(items, []text.Seg{text.S(fmt.Sprintf("%s%d failed", glyphs.Ico("fail"), tc.failed), "sum.fail")})
	}
	if tc.others > 0 {
		items = append(items, []text.Seg{text.S(fmt.Sprintf("%s%d waiting on others", glyphs.Ico("clock"), tc.others), "sum.muted")})
	}
	if wf := m.wf.SummarySegsWithoutTurns(m); len(wf) > 0 {
		items = append(items, wf)
	}
	if failing > 0 {
		items = append(items, []text.Seg{text.S(fmt.Sprintf("%s%d failing CI", glyphs.Ico("fail"), failing), "sum.fail")})
	}
	if issues > 0 {
		items = append(items, []text.Seg{text.S(fmt.Sprintf("%s%s", glyphs.Ico("issue"), text.Count(issues, "issue")), "sum.muted")})
	}
	if m.showAll {
		items = append(items, []text.Seg{text.S("showing approved ("+keymap.S(keymap.ShowApproved)+")", "sum.info")})
	}
	for _, it := range items {
		segs = append(segs, sep)
		segs = append(segs, it...)
	}
	return segs
}

// scrollPos is a scrolled view's place: the lines on screen and how far
// down they reach, "L19–40/54 74%"; "all 10" when everything fits, "end"
// at the bottom.
func scrollPos(total, top, rows int) string {
	if total <= rows {
		return fmt.Sprintf("all %d", total)
	}
	last := min(total, top+rows)
	if last >= total {
		return fmt.Sprintf("L%d–%d/%d end", top+1, last, total)
	}
	return fmt.Sprintf("L%d–%d/%d %d%%", top+1, last, total, 100*last/total)
}

// positionSegs: right side of row 1, search state and scroll position.
func (m *Model) positionSegs() []text.Seg {
	var segs []text.Seg
	if (m.view == ViewDetail || m.view == ViewPatch) && m.searchQ != "" {
		hits := m.currentHits()
		segs = append(segs, text.S(glyphs.Ico("search")+m.searchQ, "md.inline"))
		cur := 0
		if len(hits) > 0 {
			cur = m.searchCur + 1
		}
		st := "budget.low"
		if len(hits) > 0 {
			st = "faint"
		}
		segs = append(segs, text.S(fmt.Sprintf(" %d/%d  ", cur, len(hits)), st))
	}
	switch m.view {
	case ViewDetail, ViewPatch:
		lines, top := m.detailLines, m.scroll
		if m.view == ViewPatch {
			lines, top = m.patchLines, m.patchScroll
		}
		segs = append(segs, text.S(scrollPos(len(lines), top, m.bodyRows()), "pos"))
	case ViewFiles:
		if len(m.files) > 0 {
			segs = append(segs, text.S(fmt.Sprintf("%d/%d", m.fileSel+1, len(m.files)), "pos"))
		}
	}
	return segs
}

// drawStatus: the status line (second from the bottom). A message stays
// up for ToastSecs (types itself in, then fades) or until a newer one
// replaces it; results are blue, refusals and errors gold (with a shake),
// and an error stays until something supersedes it or a key is pressed.
// GitHub's wall holds the refresh, not the actions: an action's spinner,
// and an error or a toast said since the wall went up, outrank the hold,
// which shows whenever nothing newer is up.
func (m *Model) drawStatus(c *canvas.Canvas, h, w int) {
	hold := m.backoff.RateLimitWait(clock.Now())
	held := int(hold.Seconds()) > 0
	fresh := !held || m.msgSeq != m.holdSeq // said since the wall went up
	age := fx.Now() - m.statusAt
	var segs []text.Seg
	switch {
	case m.errText != "" && fresh:
		segs = []text.Seg{text.S(" ", "text"), text.S(" "+glyphs.G("err")+" ", "chip.err"), text.S(" "+m.errText, "toast.warn")}
	case m.status != "" && m.statusKind == "spin":
		segs = []text.Seg{text.S(" "+glyphs.SpinnerFrame()+" "+m.status, "spin")}
	case held && !(fresh && m.status != "" && age < fx.ToastSecs):
		segs = []text.Seg{text.S(fmt.Sprintf(" %srate limited by GitHub — refresh paused %s; raise refresh_secs if it recurs", glyphs.Ico("warn"), waitText(hold)), "toast.warn")}
	case m.status != "" && age < fx.ToastSecs:
		kind := m.statusKind
		style := "toast." + kind
		if fx.Motion == "full" && age > fx.ToastSecs-0.8 {
			style = "toast.fade"
		}
		icon := "info"
		switch kind {
		case "ok", "warn":
			icon = kind
		case "next":
			icon = "arrow"
		}
		segs = []text.Seg{text.S(" "+glyphs.Ico(icon)+m.status, style)}
	case m.warn != "" || m.upd.Stale() || m.upd.Pending():
		line, refused := m.persistentLine()
		if refused { // an install that refused stays marked as an error
			segs = []text.Seg{text.S(" ", "text"), text.S(" "+glyphs.G("err")+" ", "chip.err"), text.S(" "+line, "toast.warn")}
		} else {
			segs = []text.Seg{text.S(" "+glyphs.Ico("warn")+line, "toast.warn")}
		}
	default:
		// nothing to report: say what the selection waits on and which
		// key moves it on
		segs = m.hintSegs()
		if len(segs) == 0 {
			return
		}
		c.PutSegs(h-2, 0, ellipStatus(segs, max(0, w-1)), w, false, false)
		return
	}
	if reveal, ok := m.fx.T("toast"); ok { // types itself in
		segs = text.ClipSegs(segs, 2+int(fx.EaseOut(reveal)*float64(text.SegsWidth(segs))))
	}
	x := 0
	if shake, ok := m.fx.T("toast.shake"); ok {
		x = max(0, fx.ShakeDX(shake))
	}
	// a message wider than the line ends in an ellipsis: e shows it whole
	c.PutSegs(h-2, x, ellipStatus(segs, max(0, w-1-x)), w, false, false)
}

// ellipStatus fits a status line in width with EllipSegs, but a URL is
// shown whole or not at all: one cut mid-way reads as another address.
// The cut moves back to the space before it (e shows the line whole).
func ellipStatus(segs []text.Seg, width int) []text.Seg {
	out := text.EllipSegs(segs, width)
	if text.SegsWidth(segs) <= width || len(out) == 0 {
		return out
	}
	full := text.SegsText(out)
	body := strings.TrimSuffix(full, out[len(out)-1].Text)
	i := strings.LastIndex(body, " ")
	if i < 0 || !strings.Contains(body[i+1:], "://") && !strings.HasPrefix(body[i+1:], "http") {
		return out
	}
	more := out[len(out)-1]
	return append(text.ClipSegs(segs, text.Width(body[:i+1])), more)
}

// drawMessage is the e overlay: the last status or error message in
// full, wrapped, scrollable like the help.
func (m *Model) drawMessage(c *canvas.Canvas, h, w int) {
	bw := min(w-2, 100)
	// paragraphs (a blank line between) keep their breaks
	var lines []string
	for i, para := range strings.Split(m.lastMsg, "\n\n") {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, widgets.Wrap(para, max(10, bw-4))...)
	}
	bh := min(h-2, len(lines)+4)
	title := m.msgTitle
	if title == "" {
		title = "last message"
	}
	top, left, iw := widgets.DrawBox(c, max(1, (h-bh)/2), max(0, (w-bw)/2), bh, bw, glyphs.Ico("info")+title, "logo", "menu.title", -1)
	m.overlayDraw(c, lines, top, left, iw, bh)
}

// overlayDraw paints rows from the scroll offset into a box and the
// hint under them: how to scroll when they overflow, else any key.
func (m *Model) overlayDraw(c *canvas.Canvas, lines []string, top, left, iw, bh int) {
	room := max(0, bh-4)
	m.helpTop = max(0, min(m.helpTop, len(lines)-room))
	for i := 0; i < room && m.helpTop+i < len(lines); i++ {
		c.PutSegs(top+1+i, left, []text.Seg{text.S(lines[m.helpTop+i], "text")}, left+iw, false, false)
	}
	if bh >= 5 {
		hint := "any key closes"
		if len(lines) > room {
			hint = fmt.Sprintf("j/k scroll (%d-%d of %d)   any other key closes", m.helpTop+1, min(len(lines), m.helpTop+room), len(lines))
		}
		c.PutSegs(top+bh-3, left, []text.Seg{text.S(hint, "menu.hint")}, left+iw, false, false)
	}
}

// drawKeys: an htop-style key bar from the key table, trimmed to the
// width by priority (navigation goes first, q and ? never go).
func (m *Model) drawKeys(c *canvas.Canvas, h, w int) {
	view := m.view
	if view == ViewDetail && m.detailKind == "issue" {
		view = "issue"
	}
	help := []text.Seg{text.S(" ? ", "chip.key"), text.S(" help ", "keylabel")}
	sep := " " + glyphs.G("vbar") + " "
	room := w - 1 - text.SegsWidth(help) - text.Width(sep)
	cells := func(it barItem) int { return text.Width(" "+it.key+" ") + text.Width(" "+it.label+" ") }
	// two zones: what acts on this row (gold, first), then how to move
	// and look (blue), a rule between them
	var segs []text.Seg
	items := trimBar(m.barFor(view), room, cells)
	for i, it := range items {
		if i > 0 && items[i-1].acts && !it.acts {
			segs = append(segs, text.S(sep, "keysep"))
		}
		if it.acts {
			segs = append(segs, text.S(" "+it.key+" ", "chip.key.act"), text.S(" "+it.label+" ", "keylabel.act"))
		} else {
			segs = append(segs, text.S(" "+it.key+" ", "chip.key"), text.S(" "+it.label+" ", "keylabel"))
		}
	}
	if text.SegsWidth(segs) > room+text.Width(sep) {
		segs = nil // not even q fits: the help chip alone
	}
	c.PutSegs(h-1, 0, append(segs, help...), 0, false, false)
}

// helpKeySegs styles a packed help line ("j/k move   enter open"): each
// entry's first word is its key, in blue.
func helpKeySegs(line string) []text.Seg {
	var out []text.Seg
	for i, e := range strings.Split(line, "   ") {
		if i > 0 {
			out = append(out, text.S("   ", "text"))
		}
		k, rest, ok := strings.Cut(e, " ")
		if !ok || k == "" {
			out = append(out, text.S(e, "text"))
			continue
		}
		style := "md.inline"
		if actsHelpKey(k) {
			style = "hint.key" // gold: this key changes something
		}
		out = append(out, text.S(k, style), text.S(" "+rest, "text"))
	}
	return out
}

// drawHelp paints the help overlay.
func (m *Model) drawHelp(c *canvas.Canvas, h, w int) {
	label := func(t string) text.Seg { return text.S(text.Pad(t, 10), "section") }
	sp := text.S("  ", "text")
	names := map[byte]string{'+': "pass", 'x': "fail", '.': "queued", '~': "running", '-': "skipped", '?': "not visible"}
	ci := []text.Seg{label("CI")}
	for _, code := range []byte("+x.~-?") {
		ci = append(ci, m.ciSegs(string(code))...)
		ci = append(ci, text.S(" "+names[code], "muted"), sp)
	}
	var rows [][]text.Seg
	// the key table's groups, the workflows' rows after detail, each
	// wrapped to the box so a narrow terminal gets more rows, not less
	textW := max(20, min(w-2, 92)-14)
	// keys: each packed entry's key in blue, its words in the text color
	addKeys := func(name string, lines []string) {
		for i, line := range lines {
			l := name
			if i > 0 {
				l = ""
			}
			rows = append(rows, append([]text.Seg{label(l)}, helpKeySegs(line)...))
		}
	}
	// a workflow's prose row: its entries ("D  on a waiting run: ...",
	// "X  reject or cancel it", three spaces apart) packed whole, so a
	// key never ends a line apart from its words; an entry wider than a
	// line wraps at its words, indented under its key
	addProse := func(name, body string) {
		segs := []text.Seg{label(name)}
		for i, e := range strings.Split(body, "   ") {
			if e = strings.TrimSpace(e); e == "" {
				continue
			}
			if i > 0 {
				segs = append(segs, text.S("   ", "text"))
			}
			// a key is a short first word set off by two spaces
			if k, rest, ok := strings.Cut(e, "  "); ok && k != "" && !strings.Contains(k, " ") && text.Width(k) <= 5 {
				style := "md.inline"
				if actsHelpKey(k) {
					style = "hint.key"
				}
				// (two one-space segments: a segment that starts with two
				// spaces would begin a new field and part the key from it)
				segs = append(segs, text.S(k, style), text.S(" ", "text"), text.S(" "+rest, "text"))
				continue
			}
			segs = append(segs, text.S(e, "text"))
		}
		rows = append(rows, packFields(segs, 10+textW, []text.Seg{label("")}, []text.Seg{label(""), text.S("  ", "text")})...)
	}
	// the rule first: it explains the whole table
	rows = append(rows, []text.Seg{label("rule"), text.S("Shift", "hint.key"), text.S(" acts (and asks first)   ", "text"),
		text.S("lowercase", "md.inline"), text.S(" moves, opens and shows", "text")})
	for _, g := range helpGroups() {
		addKeys(g.label, packEntries(g.entries, textW))
		if g.label == "detail" {
			for _, kv := range m.wf.HelpRows() {
				addProse(kv[0], kv[1])
			}
		}
	}
	status := []text.Seg{label("status")}
	status = append(status, scenes.Chip("awaiting review", "chip.await")...)
	status = append(status, sp)
	status = append(status, scenes.Chip("approved by me", "chip.mine")...)
	status = append(status, sp)
	status = append(status, scenes.Chip("changes requested", "chip.changes")...)
	status = append(status, sp)
	status = append(status, scenes.Chip(model.LabelReReview, model.ChipForLabel[model.LabelReReview])...)
	status = append(status, sp)
	status = append(status, scenes.Chip(model.LabelStuck, model.ChipForLabel[model.LabelStuck])...)
	status = append(status, sp)
	status = append(status, scenes.Chip("DRAFT", "chip.draft")...)
	review := []text.Seg{label("no review")}
	review = append(review, scenes.Chip(model.LabelNoReview, model.ChipForLabel[model.LabelNoReview])...)
	review = append(review, sp)
	review = append(review, scenes.Chip("auto-merge armed", "chip.approved")...)
	review = append(review, sp)
	review = append(review, scenes.Chip("auto-merge NOT armed", "chip.state")...)
	if g := glyphs.G("marked"); g != "" {
		review = append(review, sp, text.S(g, "icon.marked"), text.S(" marked (m)", "muted"))
	}
	rows = append(rows, nil, ci, status, review)
	rows = append(rows, m.wf.LegendRows()...)
	rows = append(rows,
		[]text.Seg{label("age"), text.S("<1h ", "age.0"), text.S("<1d ", "age.1"), text.S("<1w ", "age.2"), text.S("older", "age.3")},
		m.colorsLegend(label("colors")),
		[]text.Seg{label("motion"), text.S(string([]rune(glyphs.G("spark"))[min(3, len([]rune(glyphs.G("spark")))-1)])+" ", "num.new"), text.S("new since the last refresh   ", "muted"), text.S("--motion off", "md.inline"), text.S(" stills it all   ", "muted"), text.S("z", "md.inline"), text.S(" subdued", "muted")},
		nil,
		[]text.Seg{text.S(fmt.Sprintf("%s %s icons %s %s theme %s %s motion %s %s subdued %s %s refresh every %ds", m.ver, glyphs.G("sep"), glyphs.Active(), glyphs.G("sep"), theme.Current(), glyphs.G("sep"), fx.Motion, glyphs.G("sep"), onOff(fx.Subdued()), glyphs.G("sep"), m.cfg.Display.RefreshSecs), "faint")},
	)
	if line := m.usageLine(); line != "" {
		rows = append(rows, []text.Seg{text.S(line, "faint")})
	}
	widest := 0
	for _, r := range rows {
		widest = max(widest, text.SegsWidth(r))
	}
	bw := min(w-2, max(min(92, w-2), widest+4))
	// a row wider than the box (the rule, the footer, on a narrow
	// terminal) wraps at its words, the rest of it under the labels
	inner := bw - 4
	var fit [][]text.Seg
	for _, r := range rows {
		if text.SegsWidth(r) <= inner {
			fit = append(fit, r)
			continue
		}
		// whole fields ("/approve <id>", a chip and its words) move to
		// the next line together
		fit = append(fit, packFields(r, inner, []text.Seg{label("")}, []text.Seg{label("")})...)
	}
	rows = fit
	full := min(h-2, len(rows)+4)
	t, ok := m.fx.T("help")
	bh := min(h-2, widgets.PopHeight(full, t, ok))
	ants := -1.0
	if fx.Ambient {
		ants = fx.Wave(2.5, 0)
	}
	top, left, iw := widgets.DrawBox(c, max(1, (h-bh)/2), max(0, (w-bw)/2), bh, bw, glyphs.Ico("logo")+"dillodash keys", "logo", "menu.title", ants)
	room := max(0, bh-4)
	m.helpTop = max(0, min(m.helpTop, len(rows)-room))
	for i := 0; i < room && m.helpTop+i < len(rows); i++ {
		c.PutSegs(top+1+i, left, rows[m.helpTop+i], left+iw, false, false)
	}
	if bh >= 5 && bh == full {
		hint := "any key closes"
		if len(rows) > room {
			hint = fmt.Sprintf("j/k scroll (%d-%d of %d)   any other key closes", m.helpTop+1, min(len(rows), m.helpTop+room), len(rows))
			if text.Width(hint) > iw {
				hint = fmt.Sprintf("j/k %d-%d/%d, a key closes", m.helpTop+1, min(len(rows), m.helpTop+room), len(rows))
			}
		}
		c.PutSegs(top+bh-3, left, []text.Seg{text.S(hint, "menu.hint")}, left+iw, false, false)
	}
}

// drawList paints the list view.
func (m *Model) drawList(c *canvas.Canvas, h, w int) {
	if !m.loaded {
		if m.errText != "" {
			c.PutSegs(3, 2, []text.Seg{text.S(fmt.Sprintf("%scouldn't load %s — retrying in %s (r retries now); the error is on the status line", glyphs.Ico("warn"), m.reposText(), waitText(time.Duration(max(0, m.nextRefreshAt-fx.Now())*float64(time.Second)))), "toast.warn")}, 0, false, false)
		} else {
			c.PutSegs(3, 2, []text.Seg{text.S(glyphs.SpinnerFrame()+" loading "+m.reposText()+" ...", "spin")}, 0, false, false)
			if fx.Motion == "full" {
				c.PutSegs(5, 2, fx.ScannerSegs(max(10, min(48, w-6)), fx.Wave(1.3, 0)), 0, false, false)
			}
		}
		return
	}
	if len(m.rows) == 0 {
		note := ""
		switch {
		case m.filter != "":
			note = "nothing matches the filter (Esc clears it)"
		case m.showAll:
			note = "nothing open in " + m.reposText()
		default:
			note = "all clear " + glyphs.G("sep") + " nothing awaiting your attention (" + keymap.S(keymap.ShowApproved) + " shows PRs approved by others)"
		}
		scenes.Empty(c, m.fx, h, w, note, theme.Current())
		return
	}
	top := 2
	visible := max(1, h-4)
	if cf, ok := m.modal.(*widgets.Confirm); ok {
		// the question names the selected row: keep that row in view
		// above it, not under it
		visible = max(1, min(visible, cf.Top(h, w)-top))
	}
	n := len(m.rows)
	m.listVisible = visible
	// sticky viewport: scroll only when the cursor leaves it, and keep a
	// section's header in view above its first row (when there is room
	// for both: one line shows the row, never the header alone)
	wantTop := m.selected
	if m.selected > 0 && visible > 1 && m.rows[m.selected-1].Kind == "header" {
		wantTop = m.selected - 1
	}
	if wantTop < m.listTop {
		m.listTop = wantTop
	} else if m.selected >= m.listTop+visible {
		m.listTop = m.selected - visible + 1
	}
	m.listTop = max(0, min(m.listTop, max(0, n-visible)))
	first := max(0, min(m.glideTo("list", m.listTop), max(0, n-visible)))
	L := m.listLayout(w)
	// "your turn" is a table of its own (pinLayout); its rows end with
	// their key's chip, so they are fitted to what is left, and a column
	// drops before the title is crushed
	cw := m.turnChipW()
	Lpin := m.pinLayout(w, w-cw-1)
	LpinChip := Lpin
	if cw > 0 {
		LpinChip = m.pinLayout(w-cw-1, w-cw-1)
	}
	now := fx.Now()
	trail := map[int]float64{}
	for _, t := range m.trail {
		if now-t.when < 0.3 {
			trail[t.row] = now - t.when
		}
	}
	breathe := scenes.Breathe(fx.Ambient, theme.Current() == theme.Mono)
	laid := m.layRows(first, visible, w, L, Lpin, LpinChip)
	for i := 0; i < visible && first+i < n; i++ {
		idx := first + i
		row := m.rows[idx]
		y := top + i
		right, skip := scenes.CascadeRight(m.fx, i, w)
		if skip {
			continue
		}
		if row.Kind == "header" {
			c.PutSegs(y, 0, m.headerSegs(row, w, i), right, false, false)
		} else {
			sel := idx == m.selected
			if sel {
				c.Fill(y, 0, min(w, right), "sel", true, false)
			}
			age, has := trail[idx]
			gut := scenes.Gutter(m.fx, identKey(row.Ident()), sel, breathe, age, has)
			c.PutSegs(y, 0, append(gut, text.S(" ", "text")), right, sel, false)
			lr := laid[idx]
			c.PutSegs(y, 2, lr.segs, min(2+lr.limit, right), sel, false)
			if lr.chip != nil {
				c.PutSegs(y, lr.chipX, lr.chip, min(w-1, right), sel, false)
			}
			if p, ok := row.Item.(*model.PR); ok && row.Kind == "pr" {
				if cl, ok := m.ciOf(p); ok && strings.Contains(cl.Glyphs, "~") {
					m.animating = true
				}
			} else if m.wf.LiveRow(m, row) {
				m.animating = true // a workflow row in flight (a release's rail)
			}
		}
		if right < w-1 {
			c.PutSegs(y, right, []text.Seg{text.S(glyphs.G("sel"), "fx.b6")}, 0, false, false)
		}
	}
	if n > visible {
		scenes.Scrollbar(c, top, visible, n, first, w-1)
	}
}

// laidRow is one list row ready to draw: its segments from column 2, the
// width it stops short of, and a your-turn row's key chip and where.
type laidRow struct {
	segs  []text.Seg
	rowW  int
	limit int // the cells it may fill from column 2
	chip  []text.Seg
	chipX int
}

// layRows lays out the rows of every section on screen, whole sections
// (rows above and below the screen too, so scrolling never shifts the
// grid), then lines each section's columns up (alignGrid). A your-turn
// row ends with what its key does (the section is a to-do list): it is
// laid out to stop short of that chip, so its text ends on an
// ellipsis, not cut under it.
func (m *Model) layRows(first, visible, w int, L, Lpin, LpinChip map[string]workflow.Layout) map[int]laidRow {
	n := len(m.rows)
	lo, hi := first, min(n, first+visible)
	for lo > 0 && m.rows[lo-1].Kind != "header" {
		lo--
	}
	for hi < n && m.rows[hi].Kind != "header" {
		hi++
	}
	out := map[int]laidRow{}
	for a := lo; a < hi; {
		if m.rows[a].Kind == "header" {
			a++
			continue
		}
		b := a
		for b < hi && m.rows[b].Kind != "header" {
			b++
		}
		var segs [][]text.Seg
		var limits []int
		for idx := a; idx < b; idx++ {
			row := m.rows[idx]
			lr := laidRow{rowW: w}
			lay := L[row.Kind]
			if pinned(row) {
				lay = Lpin[row.Kind]
				if chip := m.turnChip(row); chip != nil {
					if x := w - 1 - text.SegsWidth(chip); x > w/2 {
						lr.chip, lr.chipX, lr.rowW, lay = chip, x, x-1, LpinChip[row.Kind]
					}
				}
			}
			// a row stops a cell short of the scrollbar; a your-turn row
			// may end a cell before its key's chip (a chip's closing cap
			// needs that cell more than the gap does)
			lr.limit = max(0, lr.rowW-3)
			if lr.chip != nil {
				lr.limit = max(0, lr.rowW-2)
			}
			out[idx] = lr
			segs = append(segs, m.rowSegs(row, lay, lr.rowW, idx-first))
			limits = append(limits, lr.limit)
		}
		alignGrid(segs, limits)
		for k, sg := range segs {
			lr := out[a+k]
			// a row wider than its room (its trailing blanks aside) ends
			// on an ellipsis; a chip shows whole or not at all
			lr.segs = text.EllipSegs(trimUnmark(sg), limits[k])
			out[a+k] = lr
		}
		a = b
	}
	return out
}

// alignGrid puts a section's rows on one grid: the chip, then the
// author, then the title of every row that draws one starts at the
// column where the section's row with it furthest right starts it, so a
// run, a release and a PR in one section read down the same columns. A
// row joins the grid only while it loses nothing to it: once padded it
// must still fit its limit (limits are the rows' widths), or be no
// wider than it was. A row whose title its own layout cut and that ends
// the row joins too, its title cut a little more, while gridMinTitle
// cells of it are left: it had lost its end anyway. A row that would lose part
// of a whole title, or anything after it, keeps its own layout, and the
// grid is drawn again without it.
func alignGrid(rows [][]text.Seg, limits []int) {
	on := make([]bool, len(rows))
	for k := range on {
		on[k] = true
	}
	for {
		out := append([][]text.Seg(nil), rows...)
		for _, col := range []text.Attr{text.ColChip, text.ColWho, text.ColTitle} {
			target := -1
			for k, r := range out {
				if x, _ := text.ColAt(r, col); on[k] && x > target {
					target = x
				}
			}
			for k, r := range out {
				x, i := text.ColAt(r, col)
				if !on[k] || x < 0 || x >= target {
					continue // a column the row does not draw is skipped
				}
				pad := append(append([]text.Seg(nil), r[:i]...), text.S(strings.Repeat(" ", target-x), "text"))
				out[k] = append(pad, r[i:]...)
			}
		}
		dropped := false
		for k := range out {
			if w := trimmedWidth(out[k]); on[k] && w > limits[k] && w > trimmedWidth(rows[k]) {
				if recut, ok := recutTitle(out[k], limits[k]); ok {
					out[k] = recut
					continue
				}
				on[k], dropped = false, true
			}
		}
		if !dropped {
			for k := range out {
				if on[k] {
					rows[k] = out[k]
				}
			}
			return
		}
	}
}

// gridMinTitle is the least of a cut title alignGrid leaves when it
// moves the title onto the grid.
const gridMinTitle = 16

// recutTitle fits a row padded onto the grid back in limit by cutting
// its title further, when its row cut it already (text.ColCut), nothing
// but blanks follows it, and gridMinTitle cells of it, its ellipsis
// counted, stay. ok is false, and segs untouched, otherwise.
func recutTitle(segs []text.Seg, limit int) ([]text.Seg, bool) {
	x, i := text.ColAt(segs, text.ColTitle)
	if i < 0 || x+gridMinTitle > limit {
		return segs, false
	}
	for _, s := range segs[i+1:] {
		if strings.TrimSpace(s.Text) != "" {
			return segs, false
		}
	}
	if segs[i].Extra&text.ColCut == 0 {
		return segs, false // a title shown whole stays whole
	}
	// the title was cut, so it ends on the ellipsis however much is left
	more := text.Ellipsis
	if text.ASCIIOnly {
		more = "..."
	}
	core := strings.TrimSuffix(segs[i].Text, more)
	out := append([]text.Seg(nil), segs[:i+1]...)
	out[i].Text = strings.TrimRight(text.Clip(core, limit-x-text.Width(more)), " ") + more
	return out, true
}

// trimRight drops the blank cells a row ends with (a padded column with
// nothing after it), so they never count against its room: the number
// of segments left, and the last one's text trimmed. segs is unchanged.
func trimRight(segs []text.Seg) (n int, last string) {
	for n = len(segs); n > 0; n-- {
		if last = strings.TrimRight(segs[n-1].Text, " "); last != "" {
			return n, last
		}
	}
	return 0, ""
}

// trimmedWidth is the cells of segs with its trailing blanks trimmed.
func trimmedWidth(segs []text.Seg) int {
	n, last := trimRight(segs)
	if n == 0 {
		return 0
	}
	return text.SegsWidth(segs[:n-1]) + text.Width(last)
}

// trimUnmark is a copy of segs with its trailing blanks trimmed and the
// column marks dropped, ready to draw.
func trimUnmark(segs []text.Seg) []text.Seg {
	n, last := trimRight(segs)
	if n == 0 {
		return []text.Seg{}
	}
	out := make([]text.Seg, n)
	for i, s := range segs[:n] {
		s.Extra &^= text.Cols
		out[i] = s
	}
	out[n-1].Text = last
	return out
}

// drawDetail paints the open item's lines.
func (m *Model) drawDetail(c *canvas.Canvas, h, w int) {
	live := m.liveDetail()
	switch {
	case m.detailStamp != (detailStamp{m.detailVer, w, m.raw}):
		m.mdMemo = nil
		m.buildDetailLines(w) // new data, an approval, raw, resize
	case live:
		m.buildDetailLines(w) // the card's live parts; the markdown is memoized
	}
	if live {
		m.animating = true
	}
	top := 2
	visible := max(1, h-4)
	m.scroll = max(0, min(m.scroll, max(0, len(m.detailLines)-visible)))
	m.drawLines(c, m.detailLines, m.glideTo("detail", m.scroll), top, visible, w)
}

func (m *Model) drawLines(c *canvas.Canvas, lines []text.Line, first, top, visible, w int) {
	hits := map[int][]text.Span{}
	if m.searchQ != "" {
		hits = m.hitsByLine()
	}
	for i := 0; i < visible && first+i < len(lines); i++ {
		line := lines[first+i]
		y := top + i
		segs := text.OverlayHits(line.Segs, hits[first+i])
		x := 1
		if line.Band {
			// a code band starts after any timeline gutter
			if len(segs) > 0 && segs[0].Style == "tl.bar" {
				x = c.PutSegs(y, x, segs[:1], w-1, false, false)
				segs = segs[1:]
			}
			c.Fill(y, x, w-1, "band", false, true)
		}
		c.PutSegs(y, x, segs, w-1, false, line.Band)
	}
	scenes.Scrollbar(c, top, visible, len(lines), first, w-1)
}

// drawFiles paints the changed-files list.
func (m *Model) drawFiles(c *canvas.Canvas, h, w int) {
	if len(m.files) == 0 {
		c.PutSegs(3, 2, []text.Seg{text.S("(no files reported)", "faint")}, 0, false, false)
		return
	}
	top := 2
	visible := max(1, h-4)
	n := len(m.files)
	if m.fileSel < m.filesTop {
		m.filesTop = m.fileSel
	} else if m.fileSel >= m.filesTop+visible {
		m.filesTop = m.fileSel - visible + 1
	}
	m.filesTop = max(0, min(m.filesTop, max(0, n-visible)))
	first := m.glideTo("files", m.filesTop)
	aw, dw := 0, 0
	for _, f := range m.files {
		aw = max(aw, len(fmt.Sprintf("+%d", f.Additions)))
		dw = max(dw, len(fmt.Sprintf("-%d", f.Deletions)))
	}
	minus := "−"
	if glyphs.Active() == glyphs.ASCII {
		minus = "-"
	}
	for i := 0; i < visible && first+i < n; i++ {
		idx := first + i
		f := m.files[idx]
		y := top + i
		sel := idx == m.fileSel
		if sel {
			c.Fill(y, 0, w, "sel", true, false)
		}
		kind := fileKind(f.Status)
		a, d := f.Additions, f.Deletions
		total := a + d
		cells := 5
		onA, onD := 0, 0
		if total > 0 {
			onA = int(float64(cells)*float64(a)/float64(total) + 0.5)
			onD = cells - onA
		}
		bar := []text.Seg{
			text.S(strings.Repeat(glyphs.G("bar_on"), onA), "bar.add"),
			text.S(strings.Repeat(glyphs.G("bar_on"), onD), "bar.del"),
			text.S(strings.Repeat(glyphs.G("bar_off"), cells-onA-onD), "bar.none"),
		}
		dir, base := splitPath(f.Filename)
		gut := " "
		if sel {
			gut = glyphs.G("sel")
		}
		addS, delS := "zero", "zero"
		if a > 0 {
			addS = "add"
		}
		if d > 0 {
			delS = "del"
		}
		segs := []text.Seg{text.S(gut, "gutter"), text.S(" ", "text"),
			text.S(glyphs.Ico("file."+kind), "file."+kind),
			text.S(text.Pad(f.Status, 9), "file."+kind),
			text.S(text.Pad(fmt.Sprintf("+%d", a), aw)+" ", addS),
			text.S(text.Pad(fmt.Sprintf("%s%d", minus, d), dw)+" ", delS)}
		segs = append(segs, bar...)
		segs = append(segs, text.S("  ", "text"))
		// the base name is the useful part: a path too wide for the row
		// loses its directories from the left, never its end
		room := max(0, w-1-text.SegsWidth(segs))
		if text.Width(dir)+text.Width(base) > room {
			if text.Width(base) >= room {
				dir, base = "", text.EllipLeft(base, room)
			} else {
				dir = text.EllipLeft(dir, room-text.Width(base))
			}
		}
		segs = append(segs, text.S(dir, "path.dir"), text.S(base, "path.base"))
		c.PutSegs(y, 0, segs, w-1, sel, false)
	}
	if n > visible {
		scenes.Scrollbar(c, top, visible, n, first, w-1)
	}
}

func fileKind(status string) string {
	switch status {
	case "added", "removed", "modified", "renamed":
		return status
	}
	return "other"
}

func splitPath(p string) (dir, base string) {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i+1], p[i+1:]
	}
	return "", p
}

// drawPatch paints one file's diff.
func (m *Model) drawPatch(c *canvas.Canvas, h, w int) {
	// the stamp holds the width the lines were wrapped to, not the screen's
	if pw := max(20, w-3); m.patchStamp != (patchStamp{m.fileSel, pw}) {
		m.buildPatchLines(pw)
	}
	top := 2
	visible := max(1, h-4)
	m.patchScroll = max(0, min(m.patchScroll, max(0, len(m.patchLines)-visible)))
	m.drawLines(c, m.patchLines, m.glideTo("patch", m.patchScroll), top, visible, w)
}

// actsHelpKey: a help entry's key that acts (a lone capital, but the
// vim motions G and N); HJKL are the fortress's moves, under its label.
func actsHelpKey(k string) bool {
	r := []rune(k)
	return len(r) == 1 && r[0] >= 'A' && r[0] <= 'Z' && r[0] != 'G' && r[0] != 'N' && k != "HJKL"
}

// bodyRows is how many lines a scrolled view (the detail, a diff) shows:
// the screen (or the room's glass) less the header, the summary and the
// two bottom rows, as drawDetail and drawPatch lay it out.
func (m *Model) bodyRows() int { return max(1, m.layoutH()-4) }

// boolW is n when b, else 0.
func boolW(b bool, n int) int {
	if b {
		return n
	}
	return 0
}

// packFields lays a row of fields (text.Fields: each starts at a
// segment that begins with two spaces) onto lines of width cells: whole
// fields, so a key stays with its words and "/approve <id>" or a chip
// and what it means never part at a line's end. A line after the first
// starts with indent (its field's leading spaces dropped); a field wider
// than a line wraps at its words, its continuation under wrapIndent.
func packFields(segs []text.Seg, width int, indent, wrapIndent []text.Seg) [][]text.Seg {
	var out [][]text.Seg
	var cur []text.Seg
	fresh := true // cur holds nothing but its indent
	for _, f := range text.Fields(segs) {
		if !fresh && text.SegsWidth(cur)+text.SegsWidth(f) > width {
			out = append(out, cur)
			cur, fresh = append([]text.Seg(nil), indent...), true
		}
		if fresh && len(out) > 0 {
			f = trimLead(f)
		}
		if text.SegsWidth(cur)+text.SegsWidth(f) > width {
			// wider than a line by itself: its words wrap
			lines := markdown.Wrap(append(append([]text.Seg(nil), cur...), f...), width, nil, wrapIndent, false)
			for _, ln := range lines[:len(lines)-1] {
				out = append(out, ln.Segs)
			}
			cur, fresh = lines[len(lines)-1].Segs, false
			continue
		}
		cur = append(cur, f...)
		fresh = false
	}
	if !fresh || len(out) == 0 {
		out = append(out, cur)
	}
	return out
}

// trimLead drops the spaces a field starts with, and a separator
// ("  ·  ") that only parted it from the field before.
func trimLead(f []text.Seg) []text.Seg {
	out := append([]text.Seg(nil), f...)
	for len(out) > 0 {
		t := strings.TrimLeft(out[0].Text, " ")
		if strings.TrimSpace(t) == glyphs.G("sep") {
			t = ""
		}
		if t != "" {
			out[0].Text = t
			break
		}
		out = out[1:]
	}
	return out
}
