package ui

import (
	"fmt"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// ---- classification ----

// decision is a PR's chip label (workflows first, then the generic rule).
func (m *Model) decision(pr *model.PR, listed *model.PR) (label, style string, needsYou, done bool) {
	local := m.localApproved(pr)
	if pr.IsDraft {
		return model.LabelDraft, "chip.draft", false, true
	}
	if local {
		return model.LabelApprovedMe, "chip.mine", false, true
	}
	if c := m.wf.Classify(pr, listed, m.me, local); c != nil {
		return c.Label, c.Style, c.NeedsYou, c.Done
	}
	if pr.State == "MERGED" {
		// merged from here: the row says so until a refresh drops it
		return "merged", "chip.state", false, true
	}
	if s := model.StuckOf(pr, listed, m.me); s.Kind != model.StuckNone {
		if s.Mine {
			return model.LabelReReview, model.ChipForLabel[model.LabelReReview], true, false
		}
		// a conflict or a red check is the author's to clear
		mine := m.me != "" && strings.EqualFold(pr.Author.Login, m.me)
		style := model.ChipForLabel[model.LabelStuck]
		if !(mine && s.AuthorAction()) {
			style = "chip.state" // the author's to clear: gold is the viewer's move only
		}
		return model.LabelStuck, style, mine && s.AuthorAction(), false
	}
	if m.noReview.is(pr) && !pr.MyApprovalStands(m.me) {
		// nobody owes it a review: not the viewer's move, not done
		return model.LabelNoReview, model.ChipForLabel[model.LabelNoReview], false, false
	}
	label = model.DecisionLabel(pr, m.me, local)
	style = model.ChipForLabel[label]
	if style == "" {
		style = "chip.await"
	}
	return label, style, label == model.LabelAwaiting, label == model.LabelApprovedMe
}

// authorStyle is "author.me", "author.bot" or "author".
func (m *Model) authorStyle(login string) string {
	l := strings.ToLower(login)
	if l == strings.ToLower(m.me) {
		return "author.me"
	}
	if m.cfg.Agent.IsAgent(l) {
		return "author.agent" // the agent's work, not a bot's noise
	}
	if m.cfg.Bots.IsBot(l) {
		return "author.bot"
	}
	for _, b := range m.wf.BotLogins() {
		if config.IsLogin(l, b) {
			return "author.bot"
		}
	}
	return "author"
}

// who is how a login is shown: the agent by its name ([agent] name;
// short: its first word, for the list's author column), anyone else by
// login.
func (m *Model) who(login string, short bool) string {
	if m.cfg == nil || m.cfg.Agent.Name == "" || !m.cfg.Agent.IsAgent(login) {
		return login
	}
	if short {
		first, _, _ := strings.Cut(m.cfg.Agent.Name, " ")
		return first
	}
	return m.cfg.Agent.Name
}

// agentItem reports whether an open item belongs in the agent's section:
// it carries the handoff label, or (a PR) the agent opened it.
func (m *Model) agentItem(author string, labels []model.Label) bool {
	a := m.cfg.Agent
	if !a.Section {
		return false
	}
	if a.IsAgent(author) {
		return true
	}
	if a.HandoffLabel == "" {
		return false
	}
	for _, l := range labels {
		if strings.EqualFold(l.Name, a.HandoffLabel) {
			return true
		}
	}
	return false
}

// ---- the filter ----

// rowMatches: every term must appear in the row's number, title, author,
// labels or a workflow's own text. Case-insensitive.
func (m *Model) rowMatches(row workflow.Row, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	var parts []string
	switch v := row.Item.(type) {
	case *model.PR:
		parts = append(parts, fmt.Sprintf("#%d", v.Number), v.Title, v.Author.Login,
			strings.Join(v.Labels.Names(), " "), v.Repo.Name)
	case *model.Issue:
		parts = append(parts, fmt.Sprintf("#%d", v.Number), v.Title, v.Author.Login,
			strings.Join(v.Labels.Names(), " "), v.Repo.Name)
	}
	parts = append(parts, m.wf.SearchText(row))
	return workflow.MatchesTerms(parts, terms)
}

// refilter rebuilds the unified row list; placeCursor (cursor.go) puts
// the cursor back by its one rule.
func (m *Model) refilter() {
	m.pruneMarks()
	anchor, had := m.anchor()
	terms := strings.Fields(strings.ToLower(m.filter))
	var rest, agentPRs []*model.PR
	for _, p := range m.allPRs {
		row := workflow.Row{Kind: "pr", Item: p}
		if m.wf.Claims(row) {
			continue
		}
		if m.rowMatches(row, terms) {
			if m.agentItem(p.Author.Login, p.Labels.Nodes) {
				agentPRs = append(agentPRs, p)
				continue
			}
			rest = append(rest, p)
		}
	}
	var issues, agentIssues []*model.Issue
	for _, i := range m.issues {
		row := workflow.Row{Kind: "issue", Item: i}
		if m.wf.Claims(row) {
			continue
		}
		if m.rowMatches(row, terms) {
			// an issue the agent opened stays with the issues (its report
			// to the humans); one handed to it is in its queue
			if i.State != "CLOSED" && m.agentItem("", i.Labels.Nodes) {
				agentIssues = append(agentIssues, i)
				continue
			}
			issues = append(issues, i)
		}
	}
	if m.showAll {
		m.prs = rest
	} else {
		// hide PRs approved by others, but keep ones I approved visible
		// (marked, dimmed) until they're merged, so it's always evident
		// what I have and haven't approved; an approved PR that is stuck
		// (stale approval, conflict, red or blocked) stays too
		m.prs = m.prs[:0:0]
		for _, p := range rest {
			if p.ReviewDecision != "APPROVED" || m.iApproved(p) || model.StuckOf(p, nil, m.me).Kind != model.StuckNone {
				m.prs = append(m.prs, p)
			}
		}
	}
	// a PR nobody owes a review sits in its own section further down:
	// it is no one's to read, only to see merge
	var review, noReview []*model.PR
	for _, p := range m.prs {
		// the row's own chip decides, so the section and the chip agree
		// (a workflow's chip or a stuck approval outranks no review)
		if label, _, _, _ := m.decision(p, nil); label == model.LabelNoReview {
			noReview = append(noReview, p)
		} else {
			review = append(review, p)
		}
	}
	var rows []workflow.Row
	if len(review) > 0 {
		rows = append(rows, workflow.Row{Kind: "header", Item: fmt.Sprintf("pull requests (%d)", len(review))})
		for _, p := range review {
			rows = append(rows, workflow.Row{Kind: "pr", Item: p})
		}
	}
	m.agentPRs = agentPRs
	if n := len(agentPRs) + len(agentIssues); n > 0 {
		rows = append(rows, workflow.Row{Kind: "header", Item: fmt.Sprintf("with %s (%d)", m.agentName(), n)})
		for _, p := range agentPRs {
			rows = append(rows, workflow.Row{Kind: "pr", Item: p})
		}
		for _, i := range agentIssues {
			rows = append(rows, workflow.Row{Kind: "issue", Item: i})
		}
	}
	rows = append(rows, m.wf.Sections(m, terms, m.me)...)
	if len(noReview) > 0 {
		rows = append(rows, workflow.Row{Kind: "header", Item: fmt.Sprintf("%s (%d)", noReviewHeader, len(noReview))})
		for _, p := range noReview {
			rows = append(rows, workflow.Row{Kind: "pr", Item: p})
		}
	}
	m.issuesListed = len(issues)
	if len(issues) > 0 {
		rows = append(rows, workflow.Row{Kind: "header", Item: fmt.Sprintf("issues (%d)", len(issues))})
		for _, i := range issues {
			rows = append(rows, workflow.Row{Kind: "issue", Item: i})
		}
	}
	// what is the viewer's move, pinned above everything (a copy: each
	// row also stands in its own section)
	rows = append(m.yourTurnRows(rows, len(terms) > 0), rows...)
	m.rows = rows
	m.overlayPending()
	m.placeCursor(anchor, had)
}

// parkCursor settles the cursor on a selectable row near where it is:
// down first, then up, without wrapping to the far end (a row that
// vanished under the cursor must not send it to the top of the list).
func (m *Model) parkCursor() {
	n := len(m.rows)
	if n == 0 {
		m.selected = 0
		return
	}
	for i := m.selected; i < n; i++ {
		if m.rows[i].Kind != "header" {
			m.selected = i
			return
		}
	}
	for i := m.selected; i >= 0; i-- {
		if m.rows[i].Kind != "header" {
			m.selected = i
			return
		}
	}
	m.selected = 0
}

// cursorOffHeaders parks the cursor on a selectable row.
func (m *Model) cursorOffHeaders(direction int) {
	if len(m.rows) == 0 {
		m.selected = 0
		return
	}
	n := len(m.rows)
	i := m.selected
	for k := 0; k < n; k++ {
		if m.rows[i].Kind != "header" {
			m.selected = i
			return
		}
		i = ((i+direction)%n + n) % n
	}
	m.selected = 0
}

func (m *Model) moveCursor(direction int, wrap bool) {
	if len(m.rows) == 0 {
		return
	}
	n := len(m.rows)
	i := m.selected
	for k := 0; k < n; k++ {
		i += direction
		if i < 0 || i >= n {
			if !wrap {
				return
			}
			i = (i%n + n) % n
		}
		if m.rows[i].Kind != "header" {
			m.selected = i
			return
		}
	}
}

// leaveTrail: the cursor just left row; a comet tail fades out behind it.
func (m *Model) leaveTrail(row int) {
	if fx.Motion != "full" {
		return
	}
	now := fx.Now()
	var keep []trailEntry
	for _, t := range m.trail {
		if now-t.when < 0.3 && t.row != row {
			keep = append(keep, t)
		}
	}
	m.trail = append(keep, trailEntry{row, now})
	m.fx.Start("trail", 0.3, nil)
}

// glideTo is the scroll offset to draw for key: eases from where the
// screen was to target on a page-sized jump; a step of one row lands at
// once. The logical position is always target.
func (m *Model) glideTo(key string, target int) int {
	now := fx.Now()
	g, ok := m.glide[key]
	if !ok {
		g = glideEntry{target, target, 0}
	}
	p := fx.Clamp01((now - g.start) / fx.GlideSecs)
	shown := int(float64(g.from) + float64(g.to-g.from)*fx.EaseOut(p) + 0.5)
	if g.to != target {
		if fx.Motion != "full" || abs(target-shown) <= 1 {
			m.glide[key] = glideEntry{target, target, 0}
			return target
		}
		m.glide[key] = glideEntry{shown, target, now}
		m.fx.Start("glide", fx.GlideSecs, nil)
		return shown
	}
	if p < 1 {
		return shown
	}
	return target
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// ---- layout ----

// numText is the "#N" / "repo#N" / "owner/repo#N" column text of an item
// (the same rule as where, so a row and its heading agree).
func (m *Model) numText(row workflow.Row) string {
	if rk, ok := m.wf.RowKinds()[row.Kind]; ok && rk.NumText != nil {
		return rk.NumText(row)
	}
	switch v := row.Item.(type) {
	case *model.PR:
		return m.where(v.Repo, v.Number)
	case *model.Issue:
		return m.where(v.Repo, v.Number)
	}
	return ""
}

// listLayout computes column widths per row kind for this frame. When
// the title would get under 24 cells, columns drop in order.
func (m *Model) listLayout(w int) map[string]workflow.Layout {
	return m.layoutOf(w, m.rows, 0)
}

// pinLayout lays out the "your turn" section as a table of its own: its
// rows mix kinds (a release, a deploy, a review), so no row keeps a repo
// column; each names its repo in the number column ("repo#N"), and every
// row's chip starts in the same cell. narrowest is the least room any of
// its rows gets (beside its key's chip): it sizes the number column, one
// width for every row, so the chips stay in one column.
func (m *Model) pinLayout(w, narrowest int) map[string]workflow.Layout {
	var pins []workflow.Row
	for _, r := range m.rows {
		if r.Kind != "header" && pinned(r) {
			pins = append(pins, r)
		}
	}
	return m.layoutOf(w, pins, pinNumCap(narrowest))
}

// pinNumText is a your-turn row's number: the core's "repo#N", or a
// workflow row's own number with its repo folded in, where where would
// name it.
func (m *Model) pinNumText(r workflow.Row) string {
	if rk, ok := m.wf.RowKinds()[r.Kind]; ok && rk.NumText != nil {
		return m.foldRef(r.Ident().Repo, rk.NumText(r))
	}
	return m.numText(r)
}

// pinNumCap is the widest a your-turn row's number grows in w cells: the
// repo it names takes the repo column's place, but a narrow row still
// needs its chip whole. The least is 13: "infra run 412" whole, never
// "inf… run 412" (a clip that saves one cell and costs the name).
func pinNumCap(w int) int {
	switch {
	case w >= 120:
		return 24
	case w >= 50:
		return 18
	}
	return 13
}

// layoutOf lays out rows in w cells; pinCap > 0 lays them out as the
// "your turn" table, its number column at most pinCap cells.
func (m *Model) layoutOf(w int, rows []workflow.Row, pinCap int) map[string]workflow.Layout {
	pin := pinCap > 0
	lay := map[string]workflow.Layout{}
	byKind := map[string][]workflow.Row{}
	numText := m.numText
	if pin {
		numText = m.pinNumText
	}
	numW := 0
	for _, r := range rows {
		if r.Kind == "header" {
			continue
		}
		byKind[r.Kind] = append(byKind[r.Kind], r)
		if n := text.Width(numText(r)); n > numW {
			numW = n
		}
	}
	if numW < 2 {
		numW = 2
	}
	switch {
	case pin:
		// the table has no repo column to pay for: a longer repo#N,
		// clipped in its repo, keeping #N
		numW = min(numW, pinCap)
	case m.multi || m.multiOwner:
		numW = min(numW, 18) // a long repo#N is clipped in its repo, keeping #N
	}
	repoW := 0
	if m.multi {
		for _, r := range rows {
			if p, ok := r.Item.(*model.PR); ok && text.Width(p.Repo.Name) > repoW {
				repoW = text.Width(p.Repo.Name)
			}
		}
		repoW = min(workflow.RepoCap(w), repoW)
	}
	maxw := func(items []workflow.Row, f func(workflow.Row) string, cap int) int {
		n := 0
		for _, it := range items {
			if w := text.Width(f(it)); w > n {
				n = w
			}
		}
		return min(cap, n)
	}
	author := func(r workflow.Row) string {
		switch v := r.Item.(type) {
		case *model.PR:
			return text.OrQ(v.Author.Login)
		case *model.Issue:
			return text.OrQ(v.Author.Login)
		}
		return ""
	}
	// one author column width for every section: the widest author (or
	// actor) of any row on screen, so the column does not change width
	// from one section to the next
	kinds := m.wf.RowKinds()
	authorW := 0
	for _, r := range m.rows {
		a := author(r)
		if rk, ok := kinds[r.Kind]; ok && rk.Author != nil {
			a = rk.Author(r)
		}
		authorW = max(authorW, text.Width(a))
	}
	workflow.SetAuthorW(m, min(14, authorW))
	if prs := byKind["pr"]; len(prs) > 0 {
		cols := workflow.Layout{
			"chip": maxw(prs, func(r workflow.Row) string {
				l, _, _, _ := m.decision(r.Item.(*model.PR), nil)
				return l
			}, 99) + 2,
			"ci": maxw(prs, func(r workflow.Row) string {
				c, _ := m.ciOf(r.Item.(*model.PR))
				return text.SegsText(m.ciSegs(c.Glyphs))
			}, 14),
			"diff":   maxw(prs, func(r workflow.Row) string { return text.SegsText(diffSegs(r.Item.(*model.PR))) }, 99),
			"author": workflow.AuthorW(m, maxw(prs, author, 14)),
			"age":    3,
		}
		drop := []string{"diff", "age", "author", "ci", "chip"}
		if pin {
			// a your-turn row keeps its chip (what waits on you) like
			// every other kind's; its title is clipped instead
			drop = drop[:len(drop)-1]
		}
		lay["pr"] = fit(cols, w, numW, drop...)
	}
	if iss := byKind["issue"]; len(iss) > 0 {
		cols := workflow.Layout{
			"count": maxw(iss, func(r workflow.Row) string {
				return glyphs.Ico("comment") + fmt.Sprint(r.Item.(*model.Issue).Comments.TotalCount)
			}, 99),
			"author": workflow.AuthorW(m, maxw(iss, author, 14)),
			"age":    3,
		}
		// the label chip takes only the room no title needs: the whole
		// label while the longest title still fits whole, never under 16
		title := maxw(iss, func(r workflow.Row) string {
			if t, ok := r.Meta["title"].(string); ok && t != "" {
				return t
			}
			return r.Item.(*model.Issue).Title
		}, 999)
		spare := w - 3 - 2 - (numW + 1) - 1 - (cols["count"] + 1) - (cols["author"] + 1) - (cols["age"] + 1) - title
		cols["chip"] = maxw(iss, func(r workflow.Row) string { return m.issueLabel(r, 99) }, max(16, spare-2)) + 2
		lay["issue"] = fit(cols, w, numW, "age", "author", "count", "chip")
	}
	for kind, rk := range m.wf.RowKinds() {
		items := byKind[kind]
		if len(items) == 0 || rk.Layout == nil {
			continue
		}
		cols := rk.Layout(m, items, w, numW, repoW)
		if rw, ok := cols["repo"]; ok && pin {
			// laid out again as if the repo column's room were spare,
			// so no column drops for a repo column the table won't draw
			cols = rk.Layout(m, items, w+rw+1, numW, repoW)
			delete(cols, "repo")
		}
		if _, ok := cols["repo"]; !ok && rk.NumText != nil {
			// no repo column (the your-turn table, or a list too narrow
			// for one): the number names a repo where would name, never
			// a bare #N
			for _, r := range items {
				if repo := r.Ident().Repo; repo.Name != "" && m.namesRepo(repo) {
					cols[workflow.FoldRepo] = 0
					if m.multiOwner {
						cols[workflow.FoldOwner] = 0
					}
					break
				}
			}
		}
		lay[kind] = cols
	}
	return lay
}

// fit drops columns in order until the title keeps workflow.MinTitle
// cells (16 under 60 columns, where every cell counts).
func fit(cols workflow.Layout, w, numW int, dropOrder ...string) workflow.Layout {
	minTitle := workflow.MinTitle
	if w < 60 {
		minTitle = 16
	}
	return workflow.FitColumns(cols, w, numW, minTitle, dropOrder...)
}

// issueLabel is an issue row's chip, at most max cells: its first
// label, or "issue"; a workflow may override it through
// Row.Meta["label"].
func (m *Model) issueLabel(r workflow.Row, max int) string {
	if l, ok := r.Meta["label"].(string); ok && l != "" {
		return text.Ellip(l, max)
	}
	i := r.Item.(*model.Issue)
	if names := i.Labels.Names(); len(names) > 0 {
		return text.Ellip(names[0], max)
	}
	return "issue"
}

// ---- row pieces ----

var ciGlyph = map[byte][2]string{
	'+': {"pass", "ci.pass"}, 'x': {"fail", "ci.fail"}, '.': {"wait", "ci.wait"},
	'~': {"", "ci.run"}, '-': {"skip", "ci.skip"}, '?': {"unknown", "ci.unknown"},
}

// ciSegs renders CI cluster codes ('++~x', or compressed '9+1x2.') as
// styled glyphs; running checks get the animated spinner.
func (m *Model) ciSegs(codes string) []text.Seg {
	var out []text.Seg
	i := 0
	for i < len(codes) {
		count := ""
		j := i
		for j < len(codes) && codes[j] >= '0' && codes[j] <= '9' {
			j++
		}
		if j > i {
			count = codes[i:j]
			i = j
			if i >= len(codes) {
				break
			}
		}
		g, ok := ciGlyph[codes[i]]
		if !ok {
			g = ciGlyph['?']
		}
		var glyph string
		if g[0] == "" {
			glyph = glyphs.SpinnerFrame()
		} else {
			glyph = glyphs.G(g[0])
		}
		out = append(out, text.S(count+glyph, g[1]))
		i++
	}
	return out
}

// diffSegs is the +N −N diffstat.
func diffSegs(pr *model.PR) []text.Seg {
	if pr.Additions == 0 && pr.Deletions == 0 && pr.ChangedFiles == 0 && pr.HeadRefOid == "" {
		return nil
	}
	minus := "−"
	if glyphs.Active() == glyphs.ASCII {
		minus = "-"
	}
	addS, delS := "zero", "zero"
	if pr.Additions > 0 {
		addS = "add"
	}
	if pr.Deletions > 0 {
		delS = "del"
	}
	return []text.Seg{
		text.S(fmt.Sprintf("+%d", pr.Additions), addS), text.S(" ", "text"),
		text.S(fmt.Sprintf("%s%d", minus, pr.Deletions), delS),
	}
}

// rowSegs renders one list row (after the gutter). pos is the row's place
// on screen, which staggers its ambient effects.
func (m *Model) rowSegs(row workflow.Row, L workflow.Layout, w, pos int) []text.Seg {
	ambient := m.ambient
	mono := theme.Current() == theme.Mono
	switch row.Kind {
	case "pr":
		item := row.Item.(*model.PR)
		label, style, needsYou, done := m.decision(item, nil)
		icon := "pr"
		if item.IsDraft {
			icon = "draft"
		}
		istyle := "icon." + icon
		if sha := m.markOf(item); sha != "" {
			// marked for a set approve; dim once the head moved past it
			icon, istyle = "marked", "icon.marked"
			if model.ShaMoved(sha, item.HeadRefOid) {
				istyle = "icon.marked.moved"
			}
		}
		var segs []text.Seg
		if g := glyphs.G(icon); g != "" {
			segs = append(segs, text.S(g+" ", istyle))
		}
		segs = append(segs, text.S(text.Pad(text.EllipRef(m.numText(row), L["num"]), L["num"])+" ", scenes.NumStyle(m.fx, identKey(item.Ident()), "num")))
		if cw, ok := L["chip"]; ok {
			segs = append(segs, text.MarkFirst(text.PadSegs(scenes.GlintChip(label, style, pos, ambient, mono), cw), text.ColChip)...)
			segs = append(segs, text.S(" ", "text"))
		}
		c, _ := m.ciOf(item)
		if cw, ok := L["ci"]; ok {
			segs = append(segs, text.PadSegs(m.ciSegs(c.Glyphs), cw)...)
			segs = append(segs, text.S(" ", "text"))
		}
		if dw, ok := L["diff"]; ok {
			segs = append(segs, text.PadSegs(diffSegs(item), dw)...)
			segs = append(segs, text.S(" ", "text"))
		}
		if aw, ok := L["author"]; ok {
			a := text.OrQ(item.Author.Login)
			segs = append(segs, text.Mark(text.S(text.Pad(text.Ellip(m.who(a, true), aw), aw)+" ", m.authorStyle(a)), text.ColWho))
		}
		if aw, ok := L["age"]; ok {
			age, st := clock.ShortAge(item.UpdatedAt, clock.Now())
			segs = append(segs, text.S(text.Pad(age, aw)+" ", st))
		}
		tstyle := "title"
		if done {
			tstyle = "title.done"
		} else if needsYou {
			tstyle = "title.attn"
		}
		suffix := ""
		if label == model.LabelStuck || label == model.LabelReReview {
			if s := model.StuckOf(item, nil, m.me); s.Reason != "" {
				suffix = "  " + s.Reason
			}
		}
		if len(c.Failed) > 0 {
			suffix += "  " + glyphs.G("fail") + " " + strings.Join(c.Failed, ", ")
		}
		room := max(0, w-3-text.SegsWidth(segs))
		// a workflow's second chip goes after the title while it leaves
		// the title 16 cells; the suffix shares what is left
		var note []text.Seg
		nl, ns := m.wf.ChipNote(item, nil)
		if nl == "" && label == model.LabelNoReview {
			nl, ns = noReviewNote(item)
		}
		if nl != "" {
			if n := append([]text.Seg{text.S(" ", "text")}, scenes.Chip(nl, ns)...); text.SegsWidth(n) <= room-16 {
				note = n
				room -= text.SegsWidth(n)
			}
		}
		sw := min(text.Width(suffix), max(0, room-16))
		segs = append(segs, text.Mark(text.S(text.Ellip(item.Title, room-sw), tstyle), text.ColTitle))
		segs = append(segs, note...)
		if suffix != "" {
			st := "failnames"
			if t, ok := m.fx.T("cifail:" + identKey(item.Ident())); ok && int(t*8)%2 == 0 {
				st = "ci.fail.flash"
			}
			segs = append(segs, text.S(text.Ellip(suffix, sw), st))
		}
		return segs
	case "issue":
		item := row.Item.(*model.Issue)
		var segs []text.Seg
		if g := glyphs.G("issue"); g != "" {
			segs = append(segs, text.S(g+" ", "icon.issue"))
		}
		segs = append(segs, text.S(text.Pad(text.EllipRef(m.numText(row), L["num"]), L["num"])+" ", scenes.NumStyle(m.fx, identKey(item.Ident()), "num.issue")))
		if cw, ok := L["chip"]; ok {
			segs = append(segs, text.MarkFirst(text.PadSegs(scenes.Chip(m.issueLabel(row, cw-2), "chip.label"), cw), text.ColChip)...)
			segs = append(segs, text.S(" ", "text"))
		}
		if cw, ok := L["count"]; ok {
			cnt := ""
			if n := item.Comments.TotalCount; n > 0 {
				cnt = glyphs.Ico("comment") + fmt.Sprint(n)
			}
			segs = append(segs, text.S(text.Pad(cnt, cw)+" ", "count"))
		}
		if aw, ok := L["author"]; ok {
			a := text.OrQ(item.Author.Login)
			segs = append(segs, text.Mark(text.S(text.Pad(text.Ellip(m.who(a, true), aw), aw)+" ", m.authorStyle(a)), text.ColWho))
		}
		if aw, ok := L["age"]; ok {
			age, st := clock.ShortAge(item.UpdatedAt, clock.Now())
			segs = append(segs, text.S(text.Pad(age, aw)+" ", st))
		}
		room := w - 3 - text.SegsWidth(segs)
		// a workflow may draw the title's place (a night's timeline on
		// its manifest row), or say what the row is for instead
		if f, ok := row.Meta[workflow.TitleSegs].(func(int) []text.Seg); ok {
			if ts := f(room); len(ts) > 0 && text.SegsWidth(ts) <= room {
				return append(segs, ts...) // a drawing, not a title: off the grid
			}
		}
		if t, ok := row.Meta["title"].(string); ok && t != "" {
			segs = append(segs, text.Mark(text.S(text.Ellip(t, room), "faint"), text.ColTitle))
			return segs
		}
		segs = append(segs, text.Mark(text.S(text.Ellip(item.Title, room), "title"), text.ColTitle))
		return segs
	}
	if rk, ok := m.wf.RowKinds()[row.Kind]; ok && rk.Segs != nil {
		return rk.Segs(m, row, L, w, pos)
	}
	return []text.Seg{text.S(fmt.Sprintf("(%s row)", row.Kind), "faint")}
}

// splitHeaderCount splits "pull requests (6)" into its name and count;
// a header without a count keeps its whole text.
func splitHeaderCount(txt string) (name, count string) {
	if !strings.HasSuffix(txt, ")") {
		return txt, ""
	}
	i := strings.LastIndex(txt, " (")
	if i < 0 {
		return txt, ""
	}
	n := txt[i+2 : len(txt)-1]
	if n == "" {
		return txt, ""
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return txt, ""
		}
	}
	return txt[:i], n
}

// headerSegs draws section bars ('▌ pull requests  6 ────') and the
// indented sub-headers (a night), which get a workflow's countdown.
func (m *Model) headerSegs(row workflow.Row, w, pos int) []text.Seg {
	txt, _ := row.Item.(string)
	var segs []text.Seg
	if strings.HasPrefix(txt, "  ") {
		label := strings.TrimSpace(txt)
		extra, more := m.wf.HeaderExtra(m, row, w)
		segs = []text.Seg{
			text.S("   "+scenes.BoxGlyph(2)+glyphs.G("rule")+" ", "rule"),
			text.S(glyphs.Ico("clock"), "subsection"),
		}
		room := w - 2 - text.SegsWidth(segs)
		// on a narrow screen whole fields go, the last first (the
		// workflow puts its least important last); the countdown goes
		// only when the label alone fills the row
		fields := [][]text.Seg{{text.S(text.Ellip(label, room), "subsection")}}
		if len(extra) > 0 {
			fields = append(fields, extra)
		}
		fields = append(fields, text.Fields(more)...)
		segs = append(segs, text.FitFields(fields, room)...)
		segs = append(segs, text.S(" ", "text"))
	} else if isTurn, _ := row.Meta["turn"].(bool); isTurn && txt == turnHeader {
		// the your-turn section with nothing in it: one line that says so,
		// and what moves instead
		segs = []text.Seg{text.S(" "+glyphs.Ico("shield"), "section"), text.S(turnHeader, "section"), text.S("  ", "text")}
		segs = append(segs, text.S(text.Ellip(m.turnEmptyText(), max(0, w-2-text.SegsWidth(segs))), "muted"), text.S(" ", "text"))
	} else {
		name, count := splitHeaderCount(txt)
		icon := "pr"
		switch {
		case strings.Contains(name, "window"):
			icon = "queued"
		case strings.HasPrefix(name, "releases"):
			icon = "release"
		case strings.HasPrefix(name, "issues"):
			icon = "issue"
		}
		if ic, ok := row.Meta["icon"].(string); ok && ic != "" {
			icon = ic
		}
		ico := glyphs.Ico(icon)
		if ico == "" {
			ico = "  " // a set without this icon keeps the column: names line up
		}
		style := "section"
		if isTurn, _ := row.Meta["turn"].(bool); isTurn {
			style = "sum.attn" // gold: what is the viewer's move
		}
		segs = []text.Seg{text.S(" "+ico, style)}
		tail := text.S("  "+count+" ", "section.count")
		segs = append(segs, text.S(text.Ellip(name, w-2-text.SegsWidth(segs)-text.Width(tail.Text)), style), tail)
	}
	return append(segs, scenes.GleamSegs(w-1-text.SegsWidth(segs), pos)...)
}
