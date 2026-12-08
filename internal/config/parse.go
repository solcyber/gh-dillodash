package config

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// Choices for the enumerated keys.
var (
	IconChoices   = []string{"nerd", "unicode", "ascii"}
	ThemeChoices  = []string{"auto", "mono"}
	MotionChoices = []string{"full", "off"}
	MascotChoices = []string{"sprite", "ascii", "none"}
	MergeChoices  = []string{"merge", "squash", "rebase"}
)

// Load reads and parses the TOML file at path, applying the overrides.
func Load(path string, ov Overrides) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &Error{Path: path, Why: "not found"}
		}
		return nil, &Error{Path: path, Why: err.Error()}
	}
	return Parse(data, path, ov)
}

// Parse parses TOML config text. path only labels errors. The one
// impurity: the release cache default reads $XDG_CACHE_HOME and $HOME to
// expand "~"; tests use parseEnv with a fake environment.
func Parse(data []byte, path string, ov Overrides) (*Config, error) {
	return parseEnv(data, path, ov, os.Getenv)
}

// parseEnv is Parse with an explicit environment (XDG_CACHE_HOME, HOME).
func parseEnv(data []byte, path string, ov Overrides, env func(string) string) (*Config, error) {
	p := &parser{path: path, env: env, known: map[string][]string{}}
	cfg := p.parse(data, ov)
	if len(p.errs) > 0 {
		return nil, errors.Join(p.errs...)
	}
	cfg.Warnings = p.warns
	return cfg, nil
}

// parser collects errors and warnings while walking the decoded tables.
type parser struct {
	path  string
	env   func(string) string
	errs  []error
	warns []string
	known map[string][]string // key -> the sections that know it (for top-level hints)
}

func (p *parser) errf(where, format string, args ...any) {
	path := p.path
	if strings.HasPrefix(where, "--") {
		path = "" // a flag's error is the command line's, not the file's
	}
	p.errs = append(p.errs, &Error{Path: path, Where: where, Why: fmt.Sprintf(format, args...)})
}

// CheckChoice is the error for a flag's value that is none of choices
// ("" is unset, and fine): what the dashboard says, for the commands
// that read the flag without a config (--demo).
func CheckChoice(flag, v string, choices []string) error {
	if v == "" || contains(choices, v) {
		return nil
	}
	return &Error{Where: flag, Why: fmt.Sprintf("%q is not one of %s", v, strings.Join(choices, ", "))}
}

func (p *parser) warnf(where, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if where != "" {
		msg = where + ": " + msg
	}
	p.warns = append(p.warns, msg)
}

// table is one decoded TOML table and the keys read from it so far; done
// turns the keys never read into "unknown key" warnings.
type table struct {
	p    *parser
	name string // "[display]", "[workflows.release_pr]"; "" for the top level
	m    map[string]any
	used map[string]bool
}

func (p *parser) newTable(name string, m map[string]any) *table {
	if m == nil {
		m = map[string]any{}
	}
	return &table{p: p, name: name, m: m, used: map[string]bool{}}
}

// where is the error location of a key in this table.
func (t *table) where(key string) string {
	if t.name == "" {
		return key
	}
	return t.name + " " + key
}

// subName is the display name of a nested table.
func (t *table) subName(key string) string {
	if t.name == "" {
		return "[" + key + "]"
	}
	return t.name[:len(t.name)-1] + "." + key + "]"
}

func (t *table) get(key string) (any, bool) {
	t.used[key] = true
	if t.name != "" {
		sec := t.name
		t.p.known[key] = append(t.p.known[key], sec)
	}
	v, ok := t.m[key]
	return v, ok
}

func (t *table) errf(key, format string, args ...any) { t.p.errf(t.where(key), format, args...) }
func (t *table) warnf(key, format string, args ...any) {
	t.p.warnf(t.where(key), format, args...)
}

// sub reads a nested table; present is false when absent. A value of
// another type is an error and reads as absent.
func (t *table) sub(key string) (sub *table, present bool) {
	v, ok := t.get(key)
	if !ok {
		return t.p.newTable(t.subName(key), nil), false
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.errf(key, "expected a table, got %s", typeName(v))
		return t.p.newTable(t.subName(key), nil), false
	}
	return t.p.newTable(t.subName(key), m), true
}

func (t *table) str(key, def string) string {
	v, ok := t.get(key)
	if !ok {
		return def
	}
	s, ok := v.(string)
	if !ok {
		t.errf(key, "expected a string, got %s", typeName(v))
		return def
	}
	return s
}

// atLeastOne is int for a minimum reason length: 0 would let an empty
// reason through the command's own grammar, so it is raised to 1 with a
// warning.
func (t *table) atLeastOne(key string, def int) int {
	n := t.int(key, def)
	if n < 1 {
		t.warnf(key, "must be at least 1 (0 lets an empty reason through), using 1")
		return 1
	}
	return n
}

// positive reads a duration whose 0 would mean the default anyway: it
// warns and uses def, so a 0 meant as "off" is never taken silently.
func (t *table) positive(key string, def int) int {
	n := t.int(key, def)
	if v := t.m[key]; v == any(int64(0)) {
		t.warnf(key, "0 means the default, using %d", def)
		return def
	}
	return n
}

// int reads an integer; non-negative unless allowNeg.
func (t *table) int(key string, def int) int {
	v, ok := t.get(key)
	if !ok {
		return def
	}
	n, ok := v.(int64)
	if !ok {
		t.errf(key, "expected an integer, got %s", typeName(v))
		return def
	}
	if n < 0 {
		t.errf(key, "must not be negative, got %d", n)
		return def
	}
	return int(n)
}

func (t *table) boolean(key string, def bool) bool {
	v, ok := t.get(key)
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		t.errf(key, "expected a boolean (true or false), got %s", typeName(v))
		return def
	}
	return b
}

// ReleaseNowCommentMode is the release_now_dispatch value that leaves
// the dispatch to the app repo's own workflow.
const ReleaseNowCommentMode = "comment"

// dispatchMode reads release_now_dispatch: true (dillodash fires the
// dispatch), false (nobody does: no refire, no M gate), or "comment"
// (the app repo's workflow fires it; dillodash posts the comment only).
// The strings "true" and "false" read as the booleans.
func (t *table) dispatchMode(key string, def, defComment bool) (dispatch, commentOnly bool) {
	v, ok := t.get(key)
	if !ok {
		return def, defComment
	}
	switch x := v.(type) {
	case bool:
		return x, false
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case ReleaseNowCommentMode:
			return true, true
		case "true":
			return true, false
		case "false":
			return false, false
		}
		t.errf(key, "%q is not one of true, false, %q", x, ReleaseNowCommentMode)
		return def, defComment
	}
	t.errf(key, "expected true, false or %q, got %s", ReleaseNowCommentMode, typeName(v))
	return def, defComment
}

// strs reads an array of strings; absent returns a copy of def.
func (t *table) strs(key string, def []string) (out []string, present bool) {
	v, ok := t.get(key)
	if !ok {
		return append([]string(nil), def...), false
	}
	arr, ok := v.([]any)
	if !ok {
		t.errf(key, "expected an array of strings, got %s", typeName(v))
		return append([]string(nil), def...), false
	}
	out = make([]string, 0, len(arr))
	for i, e := range arr {
		s, ok := e.(string)
		if !ok {
			t.errf(key, "entry %d: expected a string, got %s", i+1, typeName(e))
			continue
		}
		out = append(out, s)
	}
	return out, true
}

// hm reads an "HH:MM" string.
func (t *table) hm(key string, def clock.HM) clock.HM {
	s, ok := t.get(key)
	if !ok {
		return def
	}
	str, ok := s.(string)
	if !ok {
		t.errf(key, "expected a string like \"23:00\", got %s", typeName(s))
		return def
	}
	v, err := clock.ParseHM(str)
	if err != nil {
		t.errf(key, "%q is not HH:MM (00:00-23:59)", str)
		return def
	}
	return v
}

// optHM reads an optional "HH:MM" string: absent or "" is nil.
func (t *table) optHM(key string) *clock.HM {
	v, ok := t.get(key)
	if !ok {
		return nil
	}
	str, ok := v.(string)
	if !ok {
		t.errf(key, "expected a string like \"23:00\", got %s", typeName(v))
		return nil
	}
	if strings.TrimSpace(str) == "" {
		return nil
	}
	hm, err := clock.ParseHM(str)
	if err != nil {
		t.errf(key, "%q is not HH:MM (00:00-23:59)", str)
		return nil
	}
	return &hm
}

// tz reads an IANA timezone name.
func (t *table) tz(key, def string) string {
	s := t.str(key, def)
	if strings.TrimSpace(s) == "" {
		t.errf(key, "must be an IANA timezone like \"America/New_York\"")
		return def
	}
	if _, err := time.LoadLocation(s); err != nil {
		t.errf(key, "%q is not an IANA timezone (like \"America/New_York\")", s)
		return def
	}
	return s
}

// choice reads a string that must be one of the choices.
func (t *table) choice(key, def string, choices []string) string {
	s := t.str(key, def)
	if !contains(choices, s) {
		t.errf(key, "%q is not one of %s", s, strings.Join(choices, ", "))
		return def
	}
	return s
}

// nonEmpty reads a string that must not be blank.
func (t *table) nonEmpty(key, def string) string {
	s := t.str(key, def)
	if strings.TrimSpace(s) == "" {
		t.errf(key, "must not be empty")
		return def
	}
	return s
}

// repos reads an array of "owner/name" strings, deduped (case-insensitive,
// first spelling wins). present is false when the key is absent.
func (t *table) repos(key string) (repos []model.Repo, present bool) {
	raw, present := t.strs(key, nil)
	if !present {
		return nil, false
	}
	return t.p.parseRepos(t.where(key), raw), true
}

func (p *parser) parseRepos(where string, raw []string) []model.Repo {
	var out []model.Repo
	seen := map[string]bool{}
	for _, s := range raw {
		r, ok := model.ParseRepo(s)
		if !ok {
			p.errf(where, "%q is not \"owner/name\"", s)
			continue
		}
		k := strings.ToLower(r.String())
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, r)
	}
	return out
}

// done warns about every key that was never read, with a suggestion.
func (t *table) done() {
	keys := make([]string, 0, len(t.m))
	for k := range t.m {
		if !t.used[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	candidates := make([]string, 0, len(t.used))
	for k := range t.used {
		candidates = append(candidates, k)
	}
	sort.Strings(candidates)
	for _, k := range keys {
		_, isTable := t.m[k].(map[string]any)
		kind := "key"
		if isTable {
			kind = "table"
		}
		hint := ""
		switch {
		case t.name == "" && isTable:
			// a top-level table: the closest known table
			if s := suggest(k, candidates); s != "" {
				hint = fmt.Sprintf(" (did you mean %s?)", t.subName(s))
			}
		case t.name == "":
			// a top-level scalar: the section that knows the key
			if s := t.p.suggestKnown(k); s != "" {
				hint = fmt.Sprintf(" (did you mean %s?)", s)
			}
		case isTable:
			if s := suggest(k, candidates); s != "" {
				hint = fmt.Sprintf(" (did you mean %s?)", t.subName(s))
			}
		default:
			if s := suggest(k, candidates); s != "" {
				hint = fmt.Sprintf(" (did you mean %s?)", s)
			}
		}
		where := t.where(k)
		if t.name == "" && isTable {
			where = "[" + k + "]"
		}
		t.p.warnf(where, "unknown %s, ignored%s", kind, hint)
	}
}

// suggestKnown finds "[section] key" for a key that belongs in a section:
// an exact match first, then the closest by edit distance.
func (p *parser) suggestKnown(key string) string {
	if secs := p.known[key]; len(secs) > 0 {
		return secs[0] + " " + key
	}
	all := make([]string, 0, len(p.known))
	for k := range p.known {
		all = append(all, k)
	}
	sort.Strings(all)
	if s := suggest(key, all); s != "" {
		return p.known[s][0] + " " + s
	}
	return ""
}

// ---------------------------------------------------------------------
// the schema
// ---------------------------------------------------------------------

func (p *parser) parse(data []byte, ov Overrides) *Config {
	var root map[string]any
	if err := toml.Unmarshal(data, &root); err != nil {
		var de *toml.DecodeError
		if errors.As(err, &de) {
			row, col := de.Position()
			p.errf("", "invalid TOML at line %d, column %d: %s", row, col, de.Error())
		} else {
			p.errf("", "invalid TOML: %s", err.Error())
		}
		return nil
	}
	cfg := Default()
	cfg.Path = p.path
	top := p.newTable("", root)

	p.parseGitHub(top, cfg)
	p.parseReviews(top, cfg, ov)
	p.parseDisplay(top, cfg, ov)
	p.parseBots(top, cfg)
	p.parseUpdate(top, cfg)
	p.parseMerge(top, cfg)
	p.parseAgent(top, cfg)

	// [repos."owner/name"] is reserved for per-repo settings
	if _, ok := top.get("repos"); ok {
		p.warnf("[repos]", "reserved for a future release, ignored")
	}

	wt, _ := top.sub("workflows")
	p.parseTerraformApprove(wt, cfg)
	p.parseMaintenanceWindow(wt, cfg)
	p.parseReleasePR(wt, cfg)
	p.parseWaitingRuns(wt, cfg)
	p.parsePromote(wt, cfg)
	p.parseDeployments(wt, cfg)
	p.parseFailedRuns(wt, cfg)
	p.parseDispatch(wt, cfg)
	wt.done()
	p.checkAllowedRepos(cfg)

	top.done()
	return cfg
}

// checkAllowedRepos warns about a workflow that writes to a repo outside
// [github] allowed_repos: the dashboard would refuse every one of its
// writes there, which is a config mistake, not a policy.
func (p *parser) checkAllowedRepos(cfg *Config) {
	if len(cfg.GitHub.AllowedRepos) == 0 {
		return
	}
	outside := func(where string, repos ...model.Repo) {
		for _, r := range repos {
			if !r.IsZero() && !cfg.GitHub.WriteAllowed(r) {
				p.warnf(where, "%s is outside [github] allowed_repos; every write there will be refused", r)
			}
		}
	}
	if ta := cfg.TerraformApprove; ta != nil {
		outside("[workflows.terraform_approve] repos", ta.Repos...)
	}
	if mw := cfg.MaintenanceWindow; mw != nil {
		outside("[workflows.maintenance_window] manifest_repo", mw.ManifestRepo)
	}
	if rp := cfg.ReleasePR; rp != nil && !rp.Auto {
		outside("[workflows.release_pr] repos", rp.Repos...)
	}
	if wr := cfg.WaitingRuns; wr != nil && !wr.Auto {
		outside("[workflows.waiting_runs] repos", wr.Repos...)
	}
	if pr := cfg.Promote; pr != nil {
		outside("[workflows.promote] repos", pr.Repos...)
	}
	for _, d := range cfg.Dispatches {
		outside(fmt.Sprintf("[[workflows.dispatch]] %q", d.Name), d.Repo)
	}
}

func (p *parser) parseGitHub(top *table, cfg *Config) {
	t, _ := top.sub("github")
	// unset: "" and the client resolves $GH_HOST, gh's default host, then
	// github.com; set, it must be a bare hostname
	host := strings.TrimSpace(t.str("host", ""))
	if strings.Contains(host, "/") || strings.Contains(host, ":") {
		t.errf("host", "%q must be a bare hostname like \"github.com\"", host)
	} else {
		cfg.GitHub.Host = host
	}
	cfg.GitHub.Login = strings.TrimSpace(t.str("login", ""))
	if team := strings.TrimSpace(t.str("approvers_team", "")); team != "" {
		if _, ok := model.ParseRepo(strings.TrimPrefix(team, "@")); !ok {
			t.errf("approvers_team", "%q is not \"org/team\"", team)
		} else {
			cfg.GitHub.ApproversTeam = strings.TrimPrefix(team, "@")
		}
	}
	cfg.GitHub.BudgetGovernor = t.boolean("budget_governor", cfg.GitHub.BudgetGovernor)
	cfg.GitHub.ApproversTeamStrict = t.boolean("approvers_team_strict", false)
	if cfg.GitHub.ApproversTeamStrict && cfg.GitHub.ApproversTeam == "" {
		t.warnf("approvers_team_strict", "has no effect without approvers_team")
	}
	if repos, ok := t.repos("allowed_repos"); ok {
		if len(repos) == 0 && !hasErrorAt(p.errs, t.where("allowed_repos")) {
			t.errf("allowed_repos", "must list at least one \"owner/name\" (leave it out to allow every repo)")
		}
		cfg.GitHub.AllowedRepos = repos
	}
	t.done()
}

// parseAgent reads [agent]: the label (and optional comment) H hands an
// item to the agent with.
func (p *parser) parseAgent(top *table, cfg *Config) {
	t, _ := top.sub("agent")
	cfg.Agent.HandoffLabel = strings.TrimSpace(t.str("handoff_label", ""))
	cfg.Agent.HandoffComment = strings.TrimSpace(t.str("handoff_comment", ""))
	cfg.Agent.Name = strings.TrimSpace(t.str("name", ""))
	cfg.Agent.Login = strings.TrimSpace(t.str("login", ""))
	cfg.Agent.Section = t.boolean("section", false)
	if cfg.Agent.Section && cfg.Agent.HandoffLabel == "" && cfg.Agent.Login == "" {
		t.warnf("section", "has nothing to show without handoff_label or login")
	}
	if cfg.Agent.HandoffComment != "" && cfg.Agent.HandoffLabel == "" {
		t.warnf("handoff_comment", "has no effect without handoff_label")
	}
	t.done()
}

func (p *parser) parseReviews(top *table, cfg *Config, ov Overrides) {
	t, _ := top.sub("reviews")
	repos, present := t.repos("repos")
	requested, _ := t.repos("requested_repos")
	if orgs, ok := t.strs("requested_orgs", nil); ok {
		seen := map[string]bool{}
		for _, o := range orgs {
			o = strings.TrimSpace(o)
			// an org name goes into a search: nothing but a login's letters
			if !orgNameRE.MatchString(o) {
				t.errf("requested_orgs", "%q is not an organization name", o)
				continue
			}
			if !seen[strings.ToLower(o)] {
				seen[strings.ToLower(o)] = true
				cfg.Reviews.RequestedOrgs = append(cfg.Reviews.RequestedOrgs, o)
			}
		}
	}
	applies, _ := t.repos("merge_applies")
	cfg.Reviews.MergeApplies = applies
	cfg.Reviews.CIRecheckSecs = t.positive("ci_recheck_secs", cfg.Reviews.CIRecheckSecs)
	t.done()

	if len(ov.Repos) > 0 {
		// --repo replaces the whole list: just those repos, every PR
		repos = p.parseRepos("--repo", ov.Repos)
		present = true
		requested = nil
		cfg.Reviews.RequestedOrgs = nil
	}
	for _, r := range requested {
		for _, full := range repos {
			if strings.EqualFold(r.String(), full.String()) {
				t.errf("requested_repos", "%s is also in repos (every open PR and issue); list it in one of the two", r)
			}
		}
	}
	cfg.Reviews.Requested = requested
	if !present {
		if !hasErrorAt(p.errs, t.where("repos")) {
			t.errf("repos", "required: at least one \"owner/name\" (or pass --repo)")
		}
	} else if len(repos) == 0 && !hasErrorAt(p.errs, t.where("repos"), "--repo") {
		t.errf("repos", "must list at least one \"owner/name\"")
	}
	cfg.Reviews.Repos = repos
}

func (p *parser) parseDisplay(top *table, cfg *Config, ov Overrides) {
	t, _ := top.sub("display")
	d := &cfg.Display
	d.RefreshSecs = t.int("refresh_secs", d.RefreshSecs)
	if d.RefreshSecs < MinRefreshSecs {
		t.warnf("refresh_secs", "%d is below the floor of %d, using %d", d.RefreshSecs, MinRefreshSecs, MinRefreshSecs)
		d.RefreshSecs = MinRefreshSecs
	}
	d.Icons = t.choice("icons", d.Icons, IconChoices)
	d.Theme = t.choice("theme", d.Theme, ThemeChoices)
	d.Motion = t.choice("motion", d.Motion, MotionChoices)
	d.Mascot = t.choice("mascot", d.Mascot, MascotChoices)
	d.Subdued = t.boolean("subdued", d.Subdued)
	d.Clock = t.boolean("clock", d.Clock)
	d.ClockTimezone = t.tz("clock_timezone", d.ClockTimezone)
	d.ClockTZLabel = strings.TrimSpace(t.str("clock_tz_label", d.ClockTZLabel))
	d.Room = t.boolean("room", d.Room)
	d.FortressEpigraph = t.boolean("fortress_epigraph", d.FortressEpigraph)
	d.IdleAfterSecs = t.int("idle_after_secs", d.IdleAfterSecs)
	if d.IdleAfterSecs > 0 && d.IdleAfterSecs < MinIdleAfterSecs {
		t.warnf("idle_after_secs", "%d is below the floor of %d, using %d", d.IdleAfterSecs, MinIdleAfterSecs, MinIdleAfterSecs)
		d.IdleAfterSecs = MinIdleAfterSecs
	}
	d.Title = t.boolean("title", d.Title)
	d.Profile = strings.TrimSpace(t.str("profile", d.Profile))
	if n := len([]rune(d.Profile)); n > 12 {
		t.errf("profile", "%q is %d characters; a header badge holds at most 12", d.Profile, n)
		d.Profile = ""
	}
	t.done()

	if ov.RefreshSecs != nil {
		d.RefreshSecs = *ov.RefreshSecs
		if d.RefreshSecs < MinRefreshSecs {
			p.warnf("--refresh", "%d is below the floor of %d, using %d", d.RefreshSecs, MinRefreshSecs, MinRefreshSecs)
			d.RefreshSecs = MinRefreshSecs
		}
	}
	override := func(flag, v string, choices []string, dst *string) {
		if v == "" {
			return
		}
		if err := CheckChoice(flag, v, choices); err != nil {
			p.errs = append(p.errs, err)
			return
		}
		*dst = v
	}
	override("--icons", ov.Icons, IconChoices, &d.Icons)
	override("--theme", ov.Theme, ThemeChoices, &d.Theme)
	override("--motion", ov.Motion, MotionChoices, &d.Motion)
	if ov.Mono {
		d.Theme = "mono"
	}
	if ov.Subdued {
		d.Subdued = true
	}
}

func (p *parser) parseBots(top *table, cfg *Config) {
	t, _ := top.sub("bots")
	raw, _ := t.strs("logins", cfg.Bots.Logins)
	var out []string
	seen := map[string]bool{}
	for i, s := range raw {
		l := strings.ToLower(strings.TrimSpace(s))
		if l == "" {
			t.errf("logins", "entry %d is empty", i+1)
			continue
		}
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	cfg.Bots.Logins = out
	t.done()
}

func (p *parser) parseUpdate(top *table, cfg *Config) {
	t, _ := top.sub("update")
	cfg.Update.Auto = t.boolean("auto", cfg.Update.Auto)
	t.done()
}

// workflowEnabled reads a workflow table's enabled flag; a table without
// one is off with a warning.
func (p *parser) workflowEnabled(wt *table, key string) (t *table, enabled bool) {
	t, present := wt.sub(key)
	if !present {
		return t, false
	}
	if _, ok := t.m["enabled"]; !ok {
		t.warnf("enabled", "missing, the workflow stays off (add enabled = true to turn it on)")
	}
	return t, t.boolean("enabled", false)
}

func (p *parser) parseTerraformApprove(wt *table, cfg *Config) {
	t, enabled := p.workflowEnabled(wt, "terraform_approve")
	w := DefaultTerraformApprove()
	if repos, ok := t.repos("repos"); ok && len(repos) > 0 {
		w.Repos = repos
	}
	w.DigestBot = strings.ToLower(t.nonEmpty("digest_bot", w.DigestBot))
	w.PlanWorkflow = t.nonEmpty("plan_workflow", w.PlanWorkflow)
	w.GateContext = t.nonEmpty("gate_context", w.GateContext)
	w.GateDonePrefixes, _ = t.strs("gate_done_prefixes", w.GateDonePrefixes)
	w.ApproveCommand = t.nonEmpty("approve_command", w.ApproveCommand)
	w.ConfirmDestroysFlag = t.nonEmpty("confirm_destroys_flag", w.ConfirmDestroysFlag)
	w.OutsideWindowFlag = t.nonEmpty("outside_window_flag", w.OutsideWindowFlag)
	w.OutsideWindowMinReason = t.atLeastOne("outside_window_min_reason", w.OutsideWindowMinReason)
	w.PreflightWorkflow = strings.TrimSpace(t.str("preflight_workflow", w.PreflightWorkflow))
	if strings.Contains(w.PreflightWorkflow, "/") {
		t.errf("preflight_workflow", "a workflow file name such as \"preflight.yml\", not a path")
		w.PreflightWorkflow = ""
	}
	w.RefuseConflicting = t.boolean("refuse_conflicting", w.RefuseConflicting)

	if raw, ok := t.get("ceremony_window"); ok {
		m, isTable := raw.(map[string]any)
		if !isTable {
			t.errf("ceremony_window", "expected a table like { timezone = \"America/New_York\", from = \"23:00\", to = \"23:30\" }, got %s", typeName(raw))
		} else {
			ct := p.newTable(t.subName("ceremony_window"), m)
			var missing []string
			for _, k := range []string{"timezone", "from", "to"} {
				if _, ok := m[k]; !ok {
					missing = append(missing, k)
				}
			}
			cw := &CeremonyWindow{}
			cw.Timezone = ct.tz("timezone", "America/New_York")
			cw.From = ct.hm("from", clock.HM{H: 23, M: 0})
			cw.To = ct.hm("to", clock.HM{H: 23, M: 28})
			ct.done()
			if len(missing) > 0 {
				t.errf("ceremony_window", "needs timezone, from and to (missing %s)", strings.Join(missing, ", "))
			} else {
				if !cw.From.Before(cw.To) {
					t.warnf("ceremony_window", "from %s is not before to %s; the window is same-day and will never be open", cw.From, cw.To)
				}
				w.CeremonyWindow = cw
			}
		}
	}
	t.done()

	if !enabled {
		return
	}
	if len(w.Repos) == 0 {
		w.Repos = append([]model.Repo(nil), cfg.Reviews.Repos...)
	}
	cfg.TerraformApprove = w
}

func (p *parser) parseMaintenanceWindow(wt *table, cfg *Config) {
	t, enabled := p.workflowEnabled(wt, "maintenance_window")
	w := DefaultMaintenanceWindow()
	if s := strings.TrimSpace(t.str("manifest_repo", "")); s != "" {
		r, ok := model.ParseRepo(s)
		if !ok {
			t.errf("manifest_repo", "%q is not \"owner/name\"", s)
		} else {
			w.ManifestRepo = r
		}
	}
	w.Timezone = t.tz("timezone", w.Timezone)
	w.TZLabel = strings.TrimSpace(t.str("tz_label", ""))
	w.Cutoff = t.hm("cutoff", w.Cutoff)
	w.Start = t.hm("start", w.Start)
	w.ReleaseFrom = t.hm("release_from", w.ReleaseFrom)
	w.End = t.hm("end", w.End)
	if !(w.Cutoff.Before(w.ReleaseFrom) && w.ReleaseFrom.Before(w.Start) && w.Start.Before(w.End)) {
		t.errf("cutoff, release_from, start, end", "expected cutoff < release_from < start < end, got %s, %s, %s, %s", w.Cutoff, w.ReleaseFrom, w.Start, w.End)
	}
	if days, ok := t.strs("attended_days", nil); ok {
		w.AttendedDays = nil
		seen := map[time.Weekday]bool{}
		for _, d := range days {
			day, known := weekday(d)
			if !known {
				t.errf("attended_days", "%q is not a weekday (mon, tue, wed, thu, fri, sat, sun)", d)
				continue
			}
			if !seen[day] {
				seen[day] = true
				w.AttendedDays = append(w.AttendedDays, day)
			}
		}
	}
	w.QueuedLabel = t.nonEmpty("queued_label", w.QueuedLabel)
	w.ScheduledLabel = t.nonEmpty("scheduled_label", w.ScheduledLabel)
	w.RolledLabel = t.nonEmpty("rolled_label", w.RolledLabel)
	w.AppliedLabel = t.nonEmpty("applied_label", w.AppliedLabel)
	w.FailedLabel = t.nonEmpty("failed_label", w.FailedLabel)
	w.PendingLabel = t.nonEmpty("pending_label", w.PendingLabel)
	w.RevertedLabel = t.nonEmpty("reverted_label", w.RevertedLabel)
	w.ManifestLabel = t.nonEmpty("manifest_label", w.ManifestLabel)
	w.ManifestTitle = t.nonEmpty("manifest_title", w.ManifestTitle)
	if !strings.Contains(w.ManifestTitle, nightPlaceholder) {
		t.errf("manifest_title", "%q must contain {night}", w.ManifestTitle)
		w.ManifestTitle = DefaultMaintenanceWindow().ManifestTitle
	}
	w.ConductorBot = strings.ToLower(t.nonEmpty("conductor_bot", w.ConductorBot))
	w.Team = strings.TrimSpace(t.str("team", ""))
	if w.Team != "" {
		if _, ok := model.ParseRepo(w.Team); !ok {
			t.errf("team", "%q is not \"org/team\"", w.Team)
		}
	}
	w.AttendCommand = t.nonEmpty("attend_command", w.AttendCommand)
	w.ReleaseCommand = t.nonEmpty("release_command", w.ReleaseCommand)
	w.CancelCommand = t.nonEmpty("cancel_command", w.CancelCommand)
	w.MissedFreezeMarker = strings.TrimSpace(t.str("missed_freeze_marker", w.MissedFreezeMarker))
	w.MissedFreezeGraceMins = t.int("missed_freeze_grace_mins", w.MissedFreezeGraceMins)
	w.MissedFreezeHint = strings.TrimSpace(t.str("missed_freeze_hint", w.MissedFreezeHint))
	w.LateSkip = t.optHM("late_skip")
	w.Closer = t.optHM("closer")
	if w.LateSkip != nil && !(w.Start.Before(*w.LateSkip) && w.LateSkip.Before(w.End)) {
		t.errf("late_skip", "expected start < late_skip < end, got %s, %s, %s", w.Start, *w.LateSkip, w.End)
		w.LateSkip = nil
	}
	if w.Closer != nil && w.Closer.Before(w.End) {
		t.errf("closer", "expected end <= closer, got %s, %s", w.End, *w.Closer)
		w.Closer = nil
	}
	p.parseReserved(t, w)
	t.done()

	if !enabled {
		return
	}
	if w.ManifestRepo.IsZero() && len(cfg.Reviews.Repos) > 0 {
		w.ManifestRepo = cfg.Reviews.Repos[0]
		if len(cfg.Reviews.Repos) > 1 {
			t.warnf("manifest_repo", "unset with %d review repos, using the first (%s)", len(cfg.Reviews.Repos), w.ManifestRepo)
		}
	}
	cfg.MaintenanceWindow = w
}

var placeholderRE = regexp.MustCompile(`\{[^{}]*\}`)

func (p *parser) parseReleasePR(wt *table, cfg *Config) {
	t, enabled := p.workflowEnabled(wt, "release_pr")
	w := DefaultReleasePR()

	if raw, ok := t.get("repos"); ok {
		switch v := raw.(type) {
		case string:
			if strings.ToLower(strings.TrimSpace(v)) != "auto" {
				t.errf("repos", "%q must be \"auto\" or a list of \"owner/name\"", v)
			}
		case []any:
			raws := make([]string, 0, len(v))
			for i, e := range v {
				s, ok := e.(string)
				if !ok {
					t.errf("repos", "entry %d: expected a string, got %s", i+1, typeName(e))
					continue
				}
				raws = append(raws, s)
			}
			repos := p.parseRepos(t.where("repos"), raws)
			if len(v) == 0 {
				t.errf("repos", "must be \"auto\" or a non-empty list of \"owner/name\"")
			}
			w.Auto = false
			w.Repos = repos
		default:
			t.errf("repos", "must be \"auto\" or a list of \"owner/name\", got %s", typeName(raw))
		}
	}
	w.Org = strings.TrimSpace(t.str("org", ""))
	w.Ruleset = t.nonEmpty("ruleset", w.Ruleset)
	w.DiscoverTTLSecs = t.int("discover_ttl_secs", w.DiscoverTTLSecs)
	cache, cachePresent := t.get("cache")
	w.Cache = DefaultReleaseCache
	if cachePresent {
		if s, ok := cache.(string); ok {
			if strings.TrimSpace(s) == "" {
				t.errf("cache", "must not be empty")
			} else {
				w.Cache = s
			}
		} else {
			t.errf("cache", "expected a string, got %s", typeName(cache))
		}
	}
	w.ProductionBranch = t.nonEmpty("production_branch", w.ProductionBranch)
	w.StagingBranch = t.nonEmpty("staging_branch", w.StagingBranch)
	w.ReleasePrefix = t.nonEmpty("release_prefix", w.ReleasePrefix)
	w.HotfixPrefix = t.nonEmpty("hotfix_prefix", w.HotfixPrefix)
	if w.ReleasePrefix == w.HotfixPrefix {
		t.errf("hotfix_prefix", "%q must differ from release_prefix", w.HotfixPrefix)
	}
	w.GoTagPrefix = t.nonEmpty("go_tag_prefix", w.GoTagPrefix)
	w.HoldTagPrefix = t.nonEmpty("hold_tag_prefix", w.HoldTagPrefix)
	w.ListOtherPRs = t.boolean("list_other_prs", w.ListOtherPRs)
	w.ReleaseNowCommand = t.nonEmpty("release_now_command", w.ReleaseNowCommand)
	w.ReleaseNowMinReason = t.atLeastOne("release_now_min_reason", w.ReleaseNowMinReason)
	w.ReleaseNowDispatch, w.ReleaseNowCommentOnly = t.dispatchMode("release_now_dispatch", w.ReleaseNowDispatch, w.ReleaseNowCommentOnly)
	w.ReleaseNowDispatchEvent = t.nonEmpty("release_now_dispatch_event", w.ReleaseNowDispatchEvent)
	w.ApplyWorkflow = strings.TrimSpace(t.str("apply_workflow", w.ApplyWorkflow))
	if strings.Contains(w.ApplyWorkflow, "/") {
		t.errf("apply_workflow", "%q must be the workflow's file name (apply.yml), not a path", w.ApplyWorkflow)
	}
	w.ApplyRunMatch = t.nonEmpty("apply_run_match", w.ApplyRunMatch)
	for _, ph := range placeholderRE.FindAllString(w.ApplyRunMatch, -1) {
		switch ph {
		case "{repo}", "{number}":
		default:
			t.errf("apply_run_match", "unknown placeholder %s (allowed: {repo} {number})", ph)
		}
	}
	if !strings.Contains(w.ApplyRunMatch, "{number}") {
		t.warnf("apply_run_match", "%q has no {number}: every release of a repo would match the same run", w.ApplyRunMatch)
	}
	w.ProgressPollSecs = t.int("progress_poll_secs", w.ProgressPollSecs)
	if w.ProgressPollSecs > 0 && w.ProgressPollSecs < MinProgressPollSecs {
		t.warnf("progress_poll_secs", "%d is below the floor of %d, using %d", w.ProgressPollSecs, MinProgressPollSecs, MinProgressPollSecs)
		w.ProgressPollSecs = MinProgressPollSecs
	}
	w.ProgressTimeoutSecs = t.positive("progress_timeout_secs", w.ProgressTimeoutSecs)
	w.ApprovalQueuesForWindow = t.boolean("approval_queues_for_window", w.ApprovalQueuesForWindow)
	w.MergeMethod = t.choice("merge_method", w.MergeMethod, MergeChoices)
	w.MergedKeepSecs = t.positive("merged_keep_secs", w.MergedKeepSecs)
	w.DeployStuckSecs = t.positive("deploy_stuck_secs", w.DeployStuckSecs)
	w.NoRunnerAfterSecs = t.int("no_runner_after_secs", w.NoRunnerAfterSecs)
	if w.NoRunnerAfterSecs > 0 && w.NoRunnerAfterSecs < MinNoRunnerAfterSecs {
		t.warnf("no_runner_after_secs", "%d is below the floor of %d, using %d", w.NoRunnerAfterSecs, MinNoRunnerAfterSecs, MinNoRunnerAfterSecs)
		w.NoRunnerAfterSecs = MinNoRunnerAfterSecs
	}
	w.DeployAutoGraceSecs = t.int("deploy_auto_grace_secs", w.DeployAutoGraceSecs)
	w.LeaseLabel = strings.TrimSpace(t.str("lease_label", w.LeaseLabel))
	w.DeployRefreshSecs = t.positive("deploy_refresh_secs", w.DeployRefreshSecs)
	w.DeployApprovalComment = t.nonEmpty("deploy_approval_comment", w.DeployApprovalComment)
	if lane, present := t.strs("lane_order", nil); present {
		seen := map[string]bool{}
		for _, r := range lane {
			r = strings.TrimSpace(r)
			if i := strings.LastIndex(r, "/"); i >= 0 {
				r = r[i+1:] // "owner/name" is accepted; the lane is by name
			}
			switch {
			case r == "":
				t.errf("lane_order", "an entry is empty")
			case seen[strings.ToLower(r)]:
				t.warnf("lane_order", "%q is listed twice; the first place counts", r)
			default:
				seen[strings.ToLower(r)] = true
				w.LaneOrder = append(w.LaneOrder, r)
			}
		}
	}
	w.ApplyBudgetMins = t.int("apply_budget_mins", w.ApplyBudgetMins)
	w.SetApprove = t.boolean("set_approve", w.SetApprove)
	w.ServerLane = t.boolean("server_lane", w.ServerLane)
	w.LaneQueuedLabel = t.nonEmpty("lane_queued_label", w.LaneQueuedLabel)
	w.LaneHeldLabel = t.nonEmpty("lane_held_label", w.LaneHeldLabel)
	for key, dst := range map[string]**regexp.Regexp{"blocked_line": &w.BlockedLine, "unblocked_line": &w.UnblockedLine, "required_line": &w.RequiredLine} {
		if s := strings.TrimSpace(t.str(key, "")); s != "" {
			if re, err := regexp.Compile("(?m)" + s); err != nil {
				t.errf(key, "not a regular expression: %s", err)
			} else {
				*dst = re
			}
		}
	}
	if w.UnblockedLine != nil && w.BlockedLine == nil {
		t.warnf("unblocked_line", "has no effect without blocked_line")
	}
	if repos, ok := t.repos("required_line_repos"); ok {
		w.RequiredLineRepos = repos
		if len(repos) > 0 && w.RequiredLine == nil {
			t.warnf("required_line_repos", "has no effect without required_line")
		}
	}
	for _, ph := range placeholderRE.FindAllString(w.DeployApprovalComment, -1) {
		switch ph {
		case "{repo}", "{number}", "{sha}":
		default:
			t.errf("deploy_approval_comment", "unknown placeholder %s (allowed: {repo} {number} {sha})", ph)
		}
	}
	t.done()

	if !enabled {
		return
	}
	if w.Org == "" {
		owners := map[string]bool{}
		var list []string
		for _, r := range cfg.Reviews.Repos {
			k := strings.ToLower(r.Owner)
			if !owners[k] {
				owners[k] = true
				list = append(list, r.Owner)
			}
		}
		switch len(list) {
		case 0:
			// no repos: that error is already reported by [reviews]
		case 1:
			w.Org = list[0]
		default:
			t.errf("org", "unset and the review repos span several owners (%s); set it", strings.Join(list, ", "))
		}
	}
	w.Cache = p.expandCache(w.Cache, w.Org)
	if w.ApprovalQueuesForWindow && cfg.MaintenanceWindow == nil {
		t.errf("approval_queues_for_window", "true needs [workflows.maintenance_window] enabled = true")
	}
	if cfg.MaintenanceWindow == nil {
		// the manifest repo is where the dispatch goes and the run lives
		for _, k := range []string{"release_now_dispatch", "apply_workflow", "progress_poll_secs"} {
			if _, set := t.m[k]; set {
				t.warnf(k, "has no effect without [workflows.maintenance_window] enabled = true (its manifest_repo runs the release)")
			}
		}
	}
	cfg.ReleasePR = w
}

func (p *parser) parseWaitingRuns(wt *table, cfg *Config) {
	t, enabled := p.workflowEnabled(wt, "waiting_runs")
	w := DefaultWaitingRuns()
	w.Auto = true // unless the file lists the repos
	if raw, ok := t.get("repos"); ok {
		switch v := raw.(type) {
		case string:
			if strings.ToLower(strings.TrimSpace(v)) != "auto" {
				t.errf("repos", "%q must be \"auto\" or a list of \"owner/name\"", v)
			}
		case []any:
			// an empty list reads nothing: said, never a quiet "auto" (a
			// warning, not release_pr's error, so a config that loaded before
			// still loads)
			if len(v) == 0 {
				t.warnf("repos", "an empty list reads no repos: using \"auto\" (write \"auto\" or name the repos)")
			} else if repos, ok := t.repos("repos"); ok && len(repos) > 0 {
				w.Auto, w.Repos = false, repos
			}
		default:
			t.errf("repos", "must be \"auto\" or a list of \"owner/name\", got %s", typeName(raw))
		}
	}
	if orgs, ok := t.get("orgs"); ok {
		list, isList := orgs.([]any)
		if !isList {
			t.errf("orgs", "expected a list of organizations, got %s", typeName(orgs))
		}
		for i, e := range list {
			o, isStr := e.(string)
			if !isStr || strings.TrimSpace(o) == "" || strings.Contains(o, "/") {
				t.errf("orgs", "entry %d: expected an organization name", i+1)
				continue
			}
			w.Orgs = append(w.Orgs, strings.TrimSpace(o))
		}
	}
	w.DiscoverTTLSecs = t.int("discover_ttl_secs", w.DiscoverTTLSecs)
	if _, present := t.get("cache"); present {
		// an empty cache path is said, and the default kept (a warning, so
		// a config that loaded before still loads)
		if c := strings.TrimSpace(t.str("cache", w.Cache)); c != "" {
			w.Cache = c
		} else if !hasErrorAt(t.p.errs, t.where("cache")) {
			t.warnf("cache", "is empty: using %s", w.Cache)
		}
	}
	w.ApprovalComment = t.nonEmpty("approval_comment", w.ApprovalComment)
	w.PollSecs = t.int("poll_secs", w.PollSecs)
	if w.PollSecs > 0 && w.PollSecs < MinWaitingPollSecs {
		t.warnf("poll_secs", "%d is below the floor of %d, using %d", w.PollSecs, MinWaitingPollSecs, MinWaitingPollSecs)
		w.PollSecs = MinWaitingPollSecs
	}
	for _, ph := range placeholderRE.FindAllString(w.ApprovalComment, -1) {
		switch ph {
		case "{repo}", "{workflow}", "{run}":
		default:
			t.errf("approval_comment", "unknown placeholder %s (allowed: {repo} {workflow} {run})", ph)
		}
	}
	t.done()

	if !enabled {
		return
	}
	if w.Auto {
		if len(w.Orgs) == 0 {
			w.Orgs = append(w.Orgs, cfg.Reviews.RequestedOrgs...)
		}
		if len(w.Orgs) == 0 {
			seen := map[string]bool{}
			for _, r := range cfg.Reviews.Repos {
				if o := strings.ToLower(r.Owner); !seen[o] {
					seen[o] = true
					w.Orgs = append(w.Orgs, r.Owner)
				}
			}
		}
		w.Cache = p.expandWaitingCache(w.Cache, strings.Join(w.Orgs, "+"))
	}
	cfg.WaitingRuns = w
}

// expandWaitingCache is expandCache for the waiting runs discovery.
func (p *parser) expandWaitingCache(cache, orgs string) string {
	if cache == DefaultWaitingCache {
		if xdg := p.env("XDG_CACHE_HOME"); xdg != "" {
			cache = filepath.Join(xdg, "dillodash", "waiting-repos-{org}.json")
		}
	}
	return p.expandCache(strings.ReplaceAll(cache, "{org}", orgs), orgs)
}

// expandCache resolves {org}, "~" and, for the default, $XDG_CACHE_HOME.
func (p *parser) expandCache(cache, org string) string {
	if cache == DefaultReleaseCache {
		if xdg := p.env("XDG_CACHE_HOME"); xdg != "" {
			cache = filepath.Join(xdg, "dillodash", "release-repos-{org}.json")
		}
	}
	cache = strings.ReplaceAll(cache, "{org}", org)
	if cache == "~" || strings.HasPrefix(cache, "~/") {
		if home := homeDir(p.env); home != "" {
			cache = filepath.Join(home, strings.TrimPrefix(cache, "~"))
		}
	}
	return cache
}

// ---------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------

func typeName(v any) string {
	switch v.(type) {
	case string:
		return "a string"
	case int64:
		return "an integer"
	case float64:
		return "a float"
	case bool:
		return "a boolean"
	case []any:
		return "an array"
	case map[string]any:
		return "a table"
	case time.Time, toml.LocalDate, toml.LocalTime, toml.LocalDateTime:
		return "a date/time"
	}
	return fmt.Sprintf("%T", v)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// hasErrorAt reports whether an error was already recorded at one of the
// locations (so a follow-up "must list at least one" is not piled on).
func hasErrorAt(errs []error, wheres ...string) bool {
	for _, err := range errs {
		var e *Error
		if errors.As(err, &e) && contains(wheres, e.Where) {
			return true
		}
	}
	return false
}

// suggest picks the closest candidate to key by edit distance, or "" when
// nothing is close. Case and -/_ differences count for nothing, and a
// candidate that extends the key (merge -> merge_method) counts as one
// edit away.
func suggest(key string, candidates []string) string {
	norm := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "-", "_") }
	k := norm(key)
	best, bestD := "", -1
	for _, c := range candidates {
		nc := norm(c)
		d := levenshtein(k, nc)
		if len(k) >= 4 && len(nc) >= 4 && (strings.HasPrefix(nc, k) || strings.HasPrefix(k, nc)) && d > 1 {
			d = 1
		}
		if bestD < 0 || d < bestD {
			best, bestD = c, d
		}
	}
	limit := len(k) / 3
	if limit < 2 {
		limit = 2
	}
	if best == "" || bestD > limit {
		return ""
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// weekday reads "tue" or "tuesday", in any case.
func weekday(s string) (time.Weekday, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	for d := time.Sunday; d <= time.Saturday; d++ {
		name := strings.ToLower(d.String())
		if s == name || s == name[:3] {
			return d, true
		}
	}
	return 0, false
}

func (p *parser) parseFailedRuns(wt *table, cfg *Config) {
	t, enabled := p.workflowEnabled(wt, "failed_runs")
	w := DefaultFailedRuns()
	w.EverySecs = t.int("every_secs", w.EverySecs)
	if w.EverySecs < MinFailedRunsEverySecs {
		t.warnf("every_secs", "%d is below the floor of %d, using %d", w.EverySecs, MinFailedRunsEverySecs, MinFailedRunsEverySecs)
		w.EverySecs = MinFailedRunsEverySecs
	}
	seen := map[string]bool{}
	if raw, ok := t.get("follow"); ok {
		arr, isArr := raw.([]any)
		if !isArr {
			t.errf("follow", "expected [[workflows.failed_runs.follow]] entries, got %s", typeName(raw))
		}
		for i, e := range arr {
			m, ok := e.(map[string]any)
			if !ok {
				t.errf("follow", "entry %d: expected a table, got %s", i+1, typeName(e))
				continue
			}
			ft := p.newTable(fmt.Sprintf("[[workflows.failed_runs.follow]] #%d", i+1), m)
			f := FailedRunsFollow{LookbackHours: DefaultFailedRunsLookbackHours}
			good := true
			repo, ok := model.ParseRepo(strings.TrimSpace(ft.str("repo", "")))
			if !ok {
				ft.errf("repo", "must be \"owner/name\"")
				good = false
			}
			f.Repo = repo
			f.Workflow = strings.TrimSpace(ft.str("workflow", ""))
			if !workflowFileRE.MatchString(f.Workflow) {
				ft.errf("workflow", "must be a workflow file's name, such as \"ci.yml\"")
				good = false
			}
			f.BranchGlob = strings.TrimSpace(ft.str("branch_glob", ""))
			if f.BranchGlob == "" {
				ft.errf("branch_glob", "name the branches to follow, such as \"fix/*\"")
				good = false
			} else if _, err := path.Match(f.BranchGlob, ""); err != nil {
				ft.errf("branch_glob", "%q is not a valid pattern (%v)", f.BranchGlob, err)
				good = false
			}
			f.LookbackHours = ft.int("lookback_hours", f.LookbackHours)
			if f.LookbackHours < 1 {
				ft.errf("lookback_hours", "must be at least 1")
				f.LookbackHours = DefaultFailedRunsLookbackHours
			}
			ft.done()
			if !good {
				continue
			}
			k := strings.ToLower(repo.String()) + ":" + strings.ToLower(f.Workflow) + "@" + f.BranchGlob
			if seen[k] {
				t.warnf("follow", "%s in %s on %s is followed twice", f.Workflow, repo, f.BranchGlob)
				continue
			}
			seen[k] = true
			w.Follow = append(w.Follow, f)
		}
	}
	t.done()
	if !enabled {
		return
	}
	if len(w.Follow) == 0 {
		t.warnf("follow", "no [[workflows.failed_runs.follow]] entries: the workflow stays off")
		return
	}
	cfg.FailedRuns = w
}

// workflowFileRE is a workflow file's name: no directory, .yml or .yaml.
var workflowFileRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.ya?ml$`)

// orgNameRE is a GitHub organization login.
var orgNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

func (p *parser) parseDeployments(wt *table, cfg *Config) {
	t, enabled := p.workflowEnabled(wt, "deployments")
	w := DefaultDeployments()
	w.EverySecs = t.int("every_secs", w.EverySecs)
	if w.EverySecs < MinDeploymentsEverySecs {
		t.warnf("every_secs", "%d is below the floor of %d, using %d", w.EverySecs, MinDeploymentsEverySecs, MinDeploymentsEverySecs)
		w.EverySecs = MinDeploymentsEverySecs
	}
	w.StaleAfterHours = t.int("stale_after_hours", w.StaleAfterHours)
	if w.StaleAfterHours == 0 {
		t.errf("stale_after_hours", "must be at least 1")
		w.StaleAfterHours = DefaultStaleAfterHours
	}
	seen := map[string]bool{}
	if raw, ok := t.get("follow"); ok {
		arr, isArr := raw.([]any)
		if !isArr {
			t.errf("follow", "expected [[workflows.deployments.follow]] entries, got %s", typeName(raw))
		}
		for i, e := range arr {
			m, ok := e.(map[string]any)
			if !ok {
				t.errf("follow", "entry %d: expected a table, got %s", i+1, typeName(e))
				continue
			}
			ft := p.newTable(fmt.Sprintf("[[workflows.deployments.follow]] #%d", i+1), m)
			f := DeploymentFollow{}
			repo, ok := model.ParseRepo(strings.TrimSpace(ft.str("repo", "")))
			if !ok {
				ft.errf("repo", "must be \"owner/name\"")
			}
			f.Repo = repo
			envs, _ := ft.strs("environments", nil)
			for _, env := range envs {
				env = strings.TrimSpace(env)
				if env == "" {
					ft.errf("environments", "an environment name is empty")
					continue
				}
				k := strings.ToLower(repo.String()) + "@" + strings.ToLower(env)
				if seen[k] {
					ft.warnf("environments", "%s in %s is followed twice", env, repo)
					continue
				}
				seen[k] = true
				f.Environments = append(f.Environments, env)
			}
			if len(envs) == 0 {
				ft.errf("environments", "list at least one environment of %s", repo)
			}
			ft.done()
			if ok && len(f.Environments) > 0 {
				w.Follow = append(w.Follow, f)
			}
		}
	}
	t.done()
	if !enabled {
		return
	}
	if len(w.Follow) == 0 {
		t.warnf("follow", "no [[workflows.deployments.follow]] entries: the workflow stays off")
		return
	}
	cfg.Deployments = w
}
