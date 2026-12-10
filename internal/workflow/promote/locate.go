package promote

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// Where is the tier a change has reached.
type Where int

const (
	// OnFirst: merged into the first tier, not yet carried to staging.
	OnFirst Where = iota
	// Promoting: a PR into staging carries it and is open.
	Promoting
	// OnStage: on staging, ahead of production.
	OnStage
	// OnProd: on production (released); not listed.
	OnProd
)

// Change is one unit of work on its way to production: a PR merged into
// the first tier, and the PR that carries it into staging (open or
// merged). A staging PR with no first-tier PR in view is a change of its
// own (First nil).
type Change struct {
	Repo  model.Repo
	First *model.PR
	Promo *model.PR
	Where Where
	// Tag is the staging unit's tag while OnStage: "go", "hold" or "".
	Tag string
	// BlockedBy is, for a go unit, the first staging unit ahead of it that
	// is not go (its PR number): the release cut stops there. 0: none.
	BlockedBy int
	// BlockedByBackmerge: that unit is a back-merge, which the lane does
	// not list (the row names it as one, so it can be found).
	BlockedByBackmerge bool
	// Runs are the newest run of each workflow on the commit of the tier
	// the change is on (the first tier's merge commit, or the staging
	// unit's); nil while it is being promoted (the PR's checks say it).
	Runs []model.WorkflowRun
	// NoRunner is how long a job of those runs has sat queued with no
	// runner picking it up (zero: none past no_runner_after_secs), and
	// NoRunnerText says which runner it asks for.
	NoRunner     time.Duration
	NoRunnerText string
}

// Number is the change's PR number: the first-tier PR's, else the
// staging PR's.
func (c *Change) Number() int {
	if c.First != nil {
		return c.First.Number
	}
	if c.Promo != nil {
		return c.Promo.Number
	}
	return 0
}

// Title is the first-tier PR's title, else the staging PR's.
func (c *Change) Title() string {
	if c.First != nil {
		return c.First.Title
	}
	if c.Promo != nil {
		return c.Promo.Title
	}
	return ""
}

// Author is who opened the first-tier PR, else the staging PR.
func (c *Change) Author() string {
	if c.First != nil {
		return c.First.Author.Login
	}
	if c.Promo != nil {
		return c.Promo.Author.Login
	}
	return ""
}

// blocker names the staging unit a go unit waits on: "#307", or
// "back-merge #307" for one the lane doesn't list.
func (c *Change) blocker() string {
	if c.BlockedByBackmerge {
		return fmt.Sprintf("back-merge #%d", c.BlockedBy)
	}
	return fmt.Sprintf("#%d", c.BlockedBy)
}

// Ident keeps a change's row apart from a PR row of the same number (the
// list's cursor follows it): the number is negated.
func (c *Change) Ident() model.Ident { return model.Ident{Repo: c.Repo, Number: -c.Number()} }

// SHA is the commit the change's current tier deployed: the first-tier
// merge commit, or the staging unit's merge commit; "" otherwise.
func (c *Change) SHA() string {
	switch c.Where {
	case OnFirst:
		return mergeOid(c.First)
	case OnStage:
		return mergeOid(c.Promo)
	}
	return ""
}

// Since is when the change reached its current tier.
func (c *Change) Since() time.Time {
	switch {
	case c.Where == Promoting && c.Promo != nil:
		return c.Promo.CreatedAt
	case c.Where == OnStage && c.Promo != nil && c.Promo.MergedAt != nil:
		return *c.Promo.MergedAt
	case c.First != nil && c.First.MergedAt != nil:
		return *c.First.MergedAt
	}
	return time.Time{}
}

func mergeOid(p *model.PR) string {
	if p == nil || p.MergeCommit == nil {
		return ""
	}
	return p.MergeCommit.Oid
}

// refRE finds a reference to a PR number in text: "#123", or
// "repo#123" / "owner/repo#123" (group 1 the owner, group 2 the repo,
// group 3 the number), never part of a longer word or number, nor
// "&#123;" (an entity).
var refRE = regexp.MustCompile(`(?:^|[^\w&./-])(?:(?:([\w.-]+)/)?([\w.-]+))?#(\d+)\b`)

// refsIn is the PR numbers of repo that text references: "#N", or
// "repo#N" / "owner/repo#N" naming repo itself. Another repo's
// "other#N" is not this repo's #N.
func refsIn(text string, repo model.Repo) map[int]bool {
	out := map[int]bool{}
	for _, m := range refRE.FindAllStringSubmatch(text, -1) {
		if m[2] != "" && (!strings.EqualFold(m[2], repo.Name) || m[1] != "" && !strings.EqualFold(m[1], repo.Owner)) {
			continue
		}
		if n, err := strconv.Atoi(m[3]); err == nil {
			out[n] = true
		}
	}
	return out
}

// refs is the PR numbers of p's repo its title or body references.
func refs(p *model.PR, repo model.Repo) map[int]bool {
	return refsIn(p.Title+"\n"+p.Body, repo)
}

// promoTitleRE is the title P gives a promotion PR: "Promote #N to
// <stage>: <title>" (a hand-made one may stop after the number).
var promoTitleRE = regexp.MustCompile(`(?i)^\s*promote #(\d+)\b`)

// How surely a staging PR promotes a first-tier change, best last: its
// body mentions #N; its title does ("Stage: thing (#N)"); its title
// starts "Promote #N"; its head is the branch P creates
// (<branch_prefix><N>-<stage>). When several staging PRs reference one
// change, the surest wins, so a "follow-up to #12" never takes #12 from
// its promotion; a body mention alone still links when nothing surer
// does (promotions opened by hand often name the change only there),
// unless the files show a merged staging PR never brought it (absent).
// A bot's twin PR into staging (twinOf) links only what nothing else
// does.
const (
	linkBody = iota + 1
	linkTitle
	linkPromoteTitle
	linkBranch
	linkTwin
)

// linkRanks is, for each first-tier PR number staging PR s references,
// how surely it promotes it (linkBody..linkBranch).
func linkRanks(s *model.PR, in Inputs) map[int]int {
	out := map[int]int{}
	set := func(n, r int) {
		if r > out[n] {
			out[n] = r
		}
	}
	for n := range refsIn(s.Body, in.Repo) {
		set(n, linkBody)
	}
	for n := range refsIn(s.Title, in.Repo) {
		set(n, linkTitle)
	}
	if m := promoTitleRE.FindStringSubmatch(s.Title); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			set(n, linkPromoteTitle)
		}
	}
	if in.BranchPrefix != "" {
		if rest, ok := strings.CutPrefix(s.HeadRefName, in.BranchPrefix); ok {
			if num, ok := strings.CutSuffix(rest, "-"+in.Stage); ok {
				if n, err := strconv.Atoi(num); err == nil && n > 0 && strconv.Itoa(n) == num {
					set(n, linkBranch)
				}
			}
		}
	}
	return out
}

// unitRE finds a staging unit's PR number in its commit subject: a merge
// commit or a squash (as the release cut reads it).
var unitRE = regexp.MustCompile(`Merge pull request #(\d+)|\(#(\d+)\)\s*$`)

// StageOrder is the PR numbers of the staging units ahead of production,
// oldest first, from the compare prod...stage: the first-parent chain
// from the head while it stays on the page. ok is false when the compare
// was cut short (more commits than the page).
func StageOrder(c ghapi.CompareResult) (units []int, ahead map[string]bool, ok bool) {
	ahead = map[string]bool{}
	bySHA := map[string]ghapi.CompareCommit{}
	for _, cm := range c.Commits {
		bySHA[cm.SHA] = cm
		ahead[cm.SHA] = true
	}
	n := c.AheadBy
	if n == 0 {
		n = len(c.Commits)
	}
	ok = n <= len(c.Commits)
	sha := ""
	if len(c.Commits) > 0 {
		sha = c.Commits[len(c.Commits)-1].SHA
	}
	seen := map[string]bool{}
	for sha != "" && !seen[sha] {
		seen[sha] = true
		cm, on := bySHA[sha]
		if !on {
			break
		}
		subject, _, _ := strings.Cut(cm.Message, "\n")
		if m := unitRE.FindStringSubmatch(subject); m != nil {
			num := m[1]
			if num == "" {
				num = m[2]
			}
			if v, err := strconv.Atoi(num); err == nil {
				units = append(units, v)
			}
		}
		if len(cm.Parents) == 0 {
			break
		}
		sha = cm.Parents[0]
	}
	for i, j := 0, len(units)-1; i < j; i, j = i+1, j-1 {
		units[i], units[j] = units[j], units[i]
	}
	return units, ahead, ok
}

// Inputs are what Locate reads of one repo.
type Inputs struct {
	Repo               model.Repo
	First, Stage, Prod string
	Set                ghapi.PromoteSet
	Units              []int           // staging units ahead of production, oldest first
	Ahead              map[string]bool // staging commits ahead of production
	AheadOK            bool            // false: the compare was cut short
	Go, Hold           map[int]bool    // tagged staging PR numbers
	// Contains reports a commit on a branch head's history (the first
	// tier's merge commit in a whole-tier promotion); errors count as no.
	Contains func(sha, head string) bool
	// Commits is a PR's own commits with their parents (nil: not known,
	// and the PR is then not taken for a back-merge).
	Commits func(p *model.PR) []ghapi.CompareCommit
	// BackmergeTitle, when set, marks a PR whose title matches as a
	// back-merge whatever its commits (a cherry-picked one has new oids).
	BackmergeTitle *regexp.Regexp
	// BranchPrefix starts the promotion branch P creates
	// (<prefix><N>-<stage>): a staging PR on it is #N's surest
	// promotion (linkRanks).
	BranchPrefix string
	// StageHead and ProdHead are staging's and production's tips as this
	// refresh's compare read them ("": not known); FirstTip the first
	// tier's, read only when a proof needs it (known false: not read;
	// nil: never). The content proof reads files at them (content.go).
	StageHead, ProdHead string
	FirstTip            func() (oid string, known bool)
	// Paths is a merged first-tier PR's changed paths; ok false when they
	// were not read or are not the whole list (nil: never known).
	Paths func(p *model.PR) (paths []string, ok bool)
	// Blob is the object id a "<rev>:<path>" expression names ("" when
	// it names nothing); known false when it was not read (nil: never
	// known).
	Blob func(expr string) (oid string, known bool)
}

// backmerger tells a back-merge made through a side branch, whose head is
// not the later tier's branch. A back-merge brings the lower tier nothing
// of its own: it carries a later tier's merge commits (staging or
// production PRs merged back down), and every one of its own commits is
// either one of those, a merge commit, or already in the history of one
// of those. That is a fixed fact about the PR, proven with the ancestry
// the workflow already asks (Contains, kept for good), never against a
// branch that moves. A branch cut from production, one that merged
// staging in to settle a conflict, a hotfix opened into staging first:
// each carries work of its own in no later tier's merge, so it is a
// change, and listed. Unknown at any step (a read failed): listed.
type backmerger struct {
	in             Inputs
	merges         map[string]time.Time // later-tier merge commits: when merged
	stageMerges    map[string]bool      // of those, staging PRs'
	stageBackmerge map[int]bool         // staging PRs that are back-merges
}

// backmergeWork caps the own commits a back-merge is proven over (each
// is an ancestry read per merge commit tried, once): a PR with more
// stays listed.
const backmergeWork = 60

// backmergeOids caps the later-tier merge commits each own commit is
// tried against, newest first (the newest usually holds the rest).
const backmergeOids = 2

// prCommitsListed is the most commits GitHub lists for a PR: a list that
// long may be cut short, so it proves nothing.
const prCommitsListed = 250

func newBackmerger(in Inputs) *backmerger {
	b := &backmerger{in: in, merges: map[string]time.Time{}, stageMerges: map[string]bool{}, stageBackmerge: map[int]bool{}}
	note := func(p *model.PR) string {
		oid := mergeOid(p)
		if oid != "" && p.MergedAt != nil {
			b.merges[oid] = *p.MergedAt
		}
		return oid
	}
	for _, p := range in.Set.ProdMerged {
		note(p)
	}
	for _, p := range in.Set.StageMerged {
		if oid := note(p); oid != "" {
			b.stageMerges[oid] = true
		}
	}
	return b
}

// intoFirst reports p, a PR into the first tier, a back-merge (of
// staging or production).
func (b *backmerger) intoFirst(p *model.PR) bool { return b.is(p, true) }

// intoStage reports p, a PR into staging, a back-merge (of production).
func (b *backmerger) intoStage(p *model.PR) bool { return b.is(p, false) }

func (b *backmerger) is(p *model.PR, first bool) bool {
	if b.in.BackmergeTitle != nil && b.in.BackmergeTitle.MatchString(p.Title) {
		return true
	}
	if b.in.Commits == nil || b.in.Contains == nil {
		return false
	}
	own := b.in.Commits(p)
	if len(own) >= prCommitsListed {
		return false // the newest commits may be past the list: unknown
	}
	var later []string
	for _, c := range own {
		if _, ok := b.merges[c.SHA]; ok && (first || !b.stageMerges[c.SHA]) {
			later = append(later, c.SHA)
		}
	}
	if len(later) == 0 {
		return false
	}
	sort.SliceStable(later, func(i, j int) bool { return b.merges[later[i]].After(b.merges[later[j]]) })
	if len(later) > backmergeOids {
		later = later[:backmergeOids]
	}
	var work []string
	for _, c := range own {
		if _, isLater := b.merges[c.SHA]; isLater || len(c.Parents) >= 2 {
			continue
		}
		work = append(work, c.SHA)
	}
	if len(work) > backmergeWork {
		return false
	}
	// every commit is asked, even after one fails: the prefetch's dry
	// run (which answers "no" for what it hasn't read) then reads them
	// all in one round, not one per round
	proven := true
	for _, sha := range work {
		found := false
		for _, oid := range later {
			if b.in.Contains(sha, oid) {
				found = true
				break
			}
		}
		proven = proven && found // false: work of its own, in no later tier's merge
	}
	return proven
}

// Located is what Locate found in one repo: the changes still on their
// way, how many reached production, and how many first-tier changes
// staging already holds by their files though no staging PR names them
// (content.go: carried), not listed.
type Located struct {
	Changes  []*Change
	Released int
	Carried  int
}

// Locate places every change of one repo (LocateAll); released counts
// what reached production.
func Locate(in Inputs) (changes []*Change, released int) {
	l := LocateAll(in)
	return l.Changes, l.Released
}

// LocateAll places every change of one repo: each first-tier PR merged
// in view, linked to the staging PR that names it (#N in its title or
// body), its bot twin into staging, or, for a whole-tier promotion (a
// staging PR from the first tier itself), the one that contains its
// merge commit; then every staging PR no first-tier PR links to.
// Back-merges (a PR from staging or production, or through a side
// branch: see backmerger) are not changes. A first-tier change no
// staging PR carries, whose files staging already holds, is not listed
// (carried).
func LocateAll(in Inputs) Located {
	var (
		changes            []*Change
		released, nCarried int
	)
	bm := newBackmerger(in)
	var stage []*model.PR
	for _, p := range append(append([]*model.PR(nil), in.Set.StageMerged...), in.Set.StageOpen...) {
		if p.HeadRefName == in.Prod {
			bm.stageBackmerge[p.Number] = true // a back-merge of production into staging
			continue
		}
		stage = append(stage, p)
	}
	named := make(map[*model.PR]map[int]int, len(stage))
	for _, s := range stage {
		named[s] = linkRanks(s, in)
	}
	// a first-tier change a production PR names (a hotfix cherry-picked
	// straight to production, "cherry-picked from #N") is released even
	// though no staging PR carried it
	shipped := map[int]bool{}
	for _, p := range in.Set.ProdMerged {
		if p.HeadRefName == in.First {
			continue // the first tier merged into production whole: its merge commit decides, not its text
		}
		for n := range refs(p, in.Repo) {
			shipped[n] = true
		}
	}
	linked := map[*model.PR]bool{}
	var firsts []*Change
	for _, f := range in.Set.FirstMerged {
		if f.HeadRefName == in.Stage || f.HeadRefName == in.Prod {
			continue // a back-merge into the first tier
		}
		var best *model.PR
		bestRank := 0
		for _, s := range stage {
			r := named[s][f.Number]
			if r == 0 || r < bestRank {
				continue
			}
			if r > bestRank || better(s, best) {
				best, bestRank = s, r
			}
		}
		if best != nil && bestRank == linkBody && best.MergedAt != nil && absent(in, f) {
			// the body of a merged staging PR names it, and the files
			// show staging never got it (an open PR hasn't landed yet:
			// its link stands)
			best = nil
		}
		if best == nil {
			if t := twinOf(f, stage, in); t != nil {
				best, bestRank = t, linkTwin
			}
		}
		if best == nil && !shipped[f.Number] && bm.intoFirst(f) {
			// a back-merge through a side branch; asked before the
			// whole-tier promotions, which carry it as they carry
			// everything on the first tier
			continue
		}
		if best == nil {
			for _, s := range stage {
				if s.HeadRefName != in.First || !after(s, f) || !better(s, best) {
					continue
				}
				if in.Contains != nil && in.Contains(mergeOid(f), s.HeadRefOid) {
					best = s
				}
			}
		}
		c := &Change{Repo: in.Repo, First: f, Promo: best}
		if best != nil {
			linked[best] = true
		}
		if best == nil && shipped[f.Number] {
			released++ // shipped to production by a PR that names it
			continue
		}
		if best == nil && carried(in, f) {
			// staging holds its files though no staging PR names it (a
			// squash or cherry-pick that named something else)
			if carriedToProd(in, f) {
				released++
			} else {
				nCarried++
			}
			continue
		}
		firsts = append(firsts, c)
	}
	var stageOwn []*Change
	for _, s := range stage {
		if linked[s] {
			continue
		}
		// a promotion of the whole first tier carries whatever the first
		// tier holds, a production hotfix merged straight down included:
		// never a back-merge
		if s.HeadRefName != in.First && bm.intoStage(s) {
			bm.stageBackmerge[s.Number] = true
			continue
		}
		stageOwn = append(stageOwn, &Change{Repo: in.Repo, Promo: s})
	}
	for _, c := range firsts {
		place(c, in, bm.stageBackmerge)
		if c.Where == OnProd {
			released++
			continue
		}
		changes = append(changes, c)
	}
	for _, c := range stageOwn {
		place(c, in, bm.stageBackmerge)
		if c.Where == OnProd {
			released++
			continue
		}
		changes = append(changes, c)
	}
	sort.SliceStable(changes, func(i, j int) bool {
		a, b := changes[i], changes[j]
		if a.Where != b.Where {
			return a.Where > b.Where // furthest along first: staging, promoting, first tier
		}
		return a.Since().Before(b.Since())
	})
	return Located{Changes: changes, Released: released, Carried: nCarried}
}

// better prefers a merged staging PR over an open one, and among merged
// ones the earliest (the change reached staging then).
func better(s, cur *model.PR) bool {
	if cur == nil {
		return true
	}
	sm, cm := s.MergedAt != nil, cur.MergedAt != nil
	if sm != cm {
		return sm
	}
	if sm {
		return s.MergedAt.Before(*cur.MergedAt)
	}
	return s.CreatedAt.Before(cur.CreatedAt)
}

// after: a staging PR merged before the first-tier PR merged can't carry
// it.
func after(s, f *model.PR) bool {
	if s.MergedAt == nil || f.MergedAt == nil {
		return true
	}
	return !s.MergedAt.Before(*f.MergedAt)
}

// place sets Where, Tag and BlockedBy; backmerges are the staging units
// known to be back-merges.
func place(c *Change, in Inputs, backmerges map[int]bool) {
	switch {
	case c.Promo == nil:
		c.Where = OnFirst
	case c.Promo.MergedAt == nil:
		c.Where = Promoting
	default:
		sha := mergeOid(c.Promo)
		onStage := in.Ahead[sha] || !in.AheadOK || sha == ""
		if !onStage {
			c.Where = OnProd
			return
		}
		c.Where = OnStage
		n := c.Promo.Number
		// a unit carrying both tags is held, as the release cut reads it:
		// hold wins, so a half-finished flip never releases a unit
		switch {
		case in.Hold[n]:
			c.Tag = "hold"
		case in.Go[n]:
			c.Tag = "go"
		}
		if c.Tag == "go" {
			for _, u := range in.Units {
				if u == n {
					break
				}
				if !in.Go[u] || in.Hold[u] {
					c.BlockedBy, c.BlockedByBackmerge = u, backmerges[u]
					break
				}
			}
		}
	}
}

// tagNumbers is the PR numbers of tag names under prefix ("go/612").
func tagNumbers(names []string, prefix string) map[int]bool {
	out := map[int]bool{}
	for _, t := range names {
		if v, err := strconv.Atoi(strings.TrimPrefix(t, prefix)); err == nil && strings.HasPrefix(t, prefix) {
			out[v] = true
		}
	}
	return out
}
