package ghapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// requestedWhose are the searches a requested repo is read through: a PR
// is listed when my review is requested (directly or through a team), I
// reviewed it (so an approval of mine that went stale still shows), or I
// opened it.
var requestedWhose = []string{"review-requested:@me", "reviewed-by:@me", "author:@me"}

// requestedQueryMax keeps one search's text under GitHub's 256-character
// limit; more repos split into more searches in the same request.
const requestedQueryMax = 200

// requestedFirst is one search's page; a PR past it is noted, not read.
const requestedFirst = 50

// requestedSearches is the search text for each alias: every group of
// repos (each group's qualifiers under requestedQueryMax) times each of
// requestedWhose.
func requestedSearches(repos []model.Repo) []string {
	return repoSearches(repos, requestedWhose)
}

// repoSearches is the search text for each group of repos (each group's
// qualifiers under requestedQueryMax) times each of whose.
func repoSearches(repos []model.Repo, whose []string) []string {
	var groups []string
	cur := ""
	for _, r := range repos {
		q := "repo:" + r.String()
		if cur != "" && len(cur)+1+len(q) > requestedQueryMax-60 {
			groups = append(groups, cur)
			cur = ""
		}
		if cur != "" {
			cur += " "
		}
		cur += q
	}
	if cur != "" {
		groups = append(groups, cur)
	}
	var out []string
	for _, g := range groups {
		for _, w := range whose {
			out = append(out, "is:pr is:open archived:false "+w+" "+g)
		}
	}
	return out
}

// requestedQuery is the GraphQL text for n searches: aliases s0..s(n-1),
// each with its own $q%d.
func requestedQuery(n int) string {
	var decl, aliases strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			decl.WriteString(", ")
		}
		fmt.Fprintf(&decl, "$q%d: String!", i)
		fmt.Fprintf(&aliases, "\n  s%d: search(query: $q%d, type: ISSUE, first: %d) {\n    issueCount\n    nodes { ... on PullRequest { ...ListPR repository { nameWithOwner } } }\n  }", i, i, requestedFirst)
	}
	return "query(" + decl.String() + ") {\n  " + rateLimitField + aliases.String() + "\n}\n" + listPRFragment
}

// requestedLightQuery is the first half of the split read of n searches
// (aliases t0..): each result reduced to its id, number and repo. The
// searches with their rows can take GitHub longer than the ten seconds
// it gives a request, and rows of repos something else reads are work
// thrown away.
func requestedLightQuery(n int) string {
	var decl, aliases strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			decl.WriteString(", ")
		}
		fmt.Fprintf(&decl, "$q%d: String!", i)
		fmt.Fprintf(&aliases, "\n  t%d: search(query: $q%d, type: ISSUE, first: %d) {\n    issueCount\n    nodes { ... on PullRequest { id number repository { nameWithOwner } } }\n  }", i, i, requestedFirst)
	}
	return "query(" + decl.String() + ") {\n  " + rateLimitField + aliases.String() + "\n}\n"
}

// requestedRowsQuery is the second half: the PRs with the ids $ids as
// list rows (alias h0), in the order asked. state tells a PR that closed
// since the search apart.
const requestedRowsQuery = "query($ids: [ID!]!) {\n  " + rateLimitField +
	"\n  h0: nodes(ids: $ids) { ... on PullRequest { state ...ListPR } }\n}\n" + listPRFragment

type requestedSearch struct {
	IssueCount int               `json:"issueCount"`
	Nodes      []json.RawMessage `json:"nodes"`
}

// ListRequested reads the open PRs of repos that ask for my review, that
// I reviewed, or that I opened: one request of aliased searches, de-duped.
// A search that fails is a note; the call fails only when the request
// does.
func (c *GitHub) ListRequested(ctx context.Context, repos []model.Repo) (ListResult, error) {
	return c.listSearches(ctx, repos, requestedSearches(repos), "requested repos")
}

// orgSearches is the search text for each org times each of
// requestedWhose.
func orgSearches(orgs []string) []string {
	var out []string
	for _, o := range orgs {
		for _, w := range requestedWhose {
			out = append(out, "is:pr is:open archived:false "+w+" org:"+o)
		}
	}
	return out
}

// ListRequestedOrgs reads the same PRs as ListRequested across whole
// organizations (`[reviews] requested_orgs`), whichever repo they are
// in, so a repo that starts asking for a review needs no config change.
// PRs of the skip repos are left out: something else already reads
// those in full.
func (c *GitHub) ListRequestedOrgs(ctx context.Context, orgs []string, skip []model.Repo) (ListResult, error) {
	if len(orgs) == 0 {
		return ListResult{}, nil
	}
	skipped := map[string]bool{}
	for _, r := range skip {
		skipped[strings.ToLower(r.String())] = true
	}
	owners := map[string]bool{}
	for _, o := range orgs {
		owners[strings.ToLower(o)] = true
	}
	keep := func(nameWithOwner string) (model.Repo, bool) {
		r, ok := model.ParseRepo(nameWithOwner)
		if !ok || skipped[strings.ToLower(nameWithOwner)] || !owners[strings.ToLower(r.Owner)] {
			return model.Repo{}, false
		}
		return r, true
	}
	return c.runSearches(ctx, orgSearches(orgs), "requested orgs", keep)
}

// ListOpenInto reads every open, non-draft PR into base in repos (the
// promote workflow's first_tier_reviews = "open"): PRs only, de-duped.
func (c *GitHub) ListOpenInto(ctx context.Context, repos []model.Repo, base string) (ListResult, error) {
	return c.listSearches(ctx, repos, repoSearches(repos, []string{"draft:false base:" + base}), "open "+base+" PRs")
}

// listSearches runs searches in one request of aliases and keeps the PRs
// of repos; what names them in notes.
func (c *GitHub) listSearches(ctx context.Context, repos []model.Repo, searches []string, what string) (ListResult, error) {
	if len(repos) == 0 {
		return ListResult{}, nil
	}
	want := map[string]model.Repo{}
	for _, r := range repos {
		want[strings.ToLower(r.String())] = r
	}
	return c.runSearches(ctx, searches, what, func(nameWithOwner string) (model.Repo, bool) {
		r, ok := want[strings.ToLower(nameWithOwner)]
		return r, ok // search never strays, but a renamed repo could
	})
}

// runSearches runs searches in one request of aliases; keep says which
// repo a result belongs to, or drops it. A request that times out or
// gets a 5xx is read again in parts (searchSplit), and searches that
// needed it, or answered slowly, go straight there from then on, as a
// heavy repo's list does (ListOpen). So do searches whose last read
// found PRs keep drops (requested_orgs finds the PRs of the repos the
// list reads in full too): the split read fetches rows only for the PRs
// kept, until a read finds none to drop.
func (c *GitHub) runSearches(ctx context.Context, searches []string, what string, keep func(nameWithOwner string) (model.Repo, bool)) (ListResult, error) {
	key := what + "\x00" + strings.Join(searches, "\n")
	if !c.isHeavySearch(key) && !c.dropsRows(key) {
		sctx, took := timeServed(ctx)
		out, found, dropped, err := c.searchWhole(sctx, searches, what, keep)
		if err == nil {
			if c.slowAfter > 0 && time.Duration(took.Load()) > c.slowAfter && found >= listLightBelow {
				c.setHeavySearch(key, true)
			}
			c.setDropsRows(key, dropped > 0)
			return out, nil
		}
		if !tooHeavy(err) || ctx.Err() != nil {
			return out, err
		}
	}
	return c.searchSplit(ctx, searches, what, keep, key)
}

// searchAlias decodes one search's answer; a search GitHub did not
// answer becomes a note on out.
func searchAlias(data gqlData, errs []gqlError, alias, what string, out *ListResult) (requestedSearch, bool) {
	var s requestedSearch
	ok, err := data.get(alias, &s)
	if err == nil && ok {
		return s, true
	}
	msg := "no answer"
	if err != nil {
		msg = err.Error()
	}
	for _, e := range errs {
		if e.pathIs(alias) && e.Message != "" {
			msg = e.Message
			break
		}
	}
	out.Partial = true
	out.Notes = append(out.Notes, what+": a search failed ("+msg+")")
	return s, false
}

// searchCapNote says when a search matched more PRs than its page holds.
func searchCapNote(s requestedSearch, search, what string, out *ListResult) {
	if s.IssueCount > len(s.Nodes) {
		out.Capped = true
		out.Notes = append(out.Notes, fmt.Sprintf("%s: showing %d of %d PRs for %q", what, len(s.Nodes), s.IssueCount, strings.Fields(search)[3]))
	}
}

// searchWhole is the one-request read: every search with its rows.
// found counts the PRs the searches returned, kept or not; dropped,
// those keep dropped.
func (c *GitHub) searchWhole(ctx context.Context, searches []string, what string, keep func(nameWithOwner string) (model.Repo, bool)) (ListResult, int, int, error) {
	var out ListResult
	vars := make(map[string]any, len(searches))
	for i, q := range searches {
		vars[fmt.Sprintf("q%d", i)] = q
	}
	data, errs, err := c.graphql(ctx, requestedQuery(len(searches)), vars)
	if err != nil {
		return out, 0, 0, err
	}
	found, dropped := 0, 0
	seen := map[model.Ident]bool{}
	for i := range searches {
		s, ok := searchAlias(data, errs, fmt.Sprintf("s%d", i), what, &out)
		if !ok {
			continue
		}
		found += len(s.Nodes)
		for _, raw := range s.Nodes {
			var where struct {
				Repository struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"repository"`
			}
			var pr model.PR
			if json.Unmarshal(raw, &where) != nil || json.Unmarshal(raw, &pr) != nil || pr.Number == 0 {
				continue
			}
			repo, ok := keep(where.Repository.NameWithOwner)
			if !ok {
				dropped++
				continue
			}
			pr.Repo = repo
			if seen[pr.Ident()] {
				continue
			}
			seen[pr.Ident()] = true
			p := pr
			out.PRs = append(out.PRs, &p)
		}
		searchCapNote(s, searches[i], what, &out)
	}
	return out, found, dropped, nil
}

// searchSplit reads searches in parts: which PRs they match first (id,
// number and repo), then the rows of the PRs keep keeps, listRowsChunk
// to a request, a few in flight. A PR of a repo keep drops costs no row.
// Its error is a request failure that left nothing read. A read that
// worked settles whether these searches go this way next time (heavy,
// or with PRs to drop).
func (c *GitHub) searchSplit(ctx context.Context, searches []string, what string, keep func(nameWithOwner string) (model.Repo, bool), key string) (ListResult, error) {
	var out ListResult
	vars := make(map[string]any, len(searches))
	for i, q := range searches {
		vars[fmt.Sprintf("q%d", i)] = q
	}
	data, errs, err := c.graphql(ctx, requestedLightQuery(len(searches)), vars)
	if err != nil {
		return out, err
	}
	found, dropped := 0, 0
	seen := map[model.Ident]bool{}
	var ids []string
	var repos []model.Repo
	for i := range searches {
		s, ok := searchAlias(data, errs, fmt.Sprintf("t%d", i), what, &out)
		if !ok {
			continue
		}
		found += len(s.Nodes)
		for _, raw := range s.Nodes {
			var hit struct {
				ID         string `json:"id"`
				Number     int    `json:"number"`
				Repository struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"repository"`
			}
			if json.Unmarshal(raw, &hit) != nil || hit.Number == 0 || hit.ID == "" {
				continue
			}
			repo, ok := keep(hit.Repository.NameWithOwner)
			if !ok {
				dropped++
				continue
			}
			id := model.Ident{Repo: repo, Number: hit.Number}
			if seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, hit.ID)
			repos = append(repos, repo)
		}
		searchCapNote(s, searches[i], what, &out)
	}
	nchunks := (len(ids) + listRowsChunk - 1) / listRowsChunk
	rows := make([]listRows, nchunks)
	var g errgroup.Group
	g.SetLimit(listWorkers)
	for i := range nchunks {
		g.Go(func() error {
			lo, hi := i*listRowsChunk, min((i+1)*listRowsChunk, len(ids))
			rows[i] = c.searchRows(ctx, ids[lo:hi], repos[lo:hi], true)
			return nil
		})
	}
	_ = g.Wait()
	unread := 0
	var cause error
	for _, part := range rows {
		if part.err != nil && (cause == nil || (IsRateLimit(part.err) && !IsRateLimit(cause))) {
			cause = part.err
		}
		unread += part.unread
		out.PRs = append(out.PRs, part.prs...)
	}
	if cause != nil && (IsRateLimit(cause) || unread == len(ids)) {
		return ListResult{}, cause
	}
	if unread > 0 {
		out.Partial = true
		out.Notes = append(out.Notes, fmt.Sprintf("%s: couldn't read %d of %d PRs — r retries", what, unread, len(ids)))
	}
	// heavy is the rows it reads: a read split only to skip dropped rows
	// is not slow, and must not stay split once nothing is dropped
	c.setHeavySearch(key, found-dropped >= listLightBelow)
	c.setDropsRows(key, dropped > 0)
	return out, nil
}

// searchRows reads the PRs with ids as list rows; repos[i] is the repo
// of ids[i]. As listRows: a request that times out or gets a 5xx is
// tried once more as two halves, a rate limit never.
func (c *GitHub) searchRows(ctx context.Context, ids []string, repos []model.Repo, halve bool) listRows {
	data, _, err := c.graphql(ctx, requestedRowsQuery, map[string]any{"ids": ids})
	if err != nil {
		if halve && len(ids) > 1 && tooHeavy(err) && ctx.Err() == nil {
			mid := len(ids) / 2
			a := c.searchRows(ctx, ids[:mid], repos[:mid], false)
			if IsRateLimit(a.err) {
				return listRows{unread: len(ids), err: a.err}
			}
			b := c.searchRows(ctx, ids[mid:], repos[mid:], false)
			if IsRateLimit(b.err) {
				return listRows{unread: len(ids), err: b.err}
			}
			out := listRows{prs: append(a.prs, b.prs...), unread: a.unread + b.unread, err: a.err}
			if out.err == nil {
				out.err = b.err
			}
			return out
		}
		return listRows{unread: len(ids), err: err}
	}
	var nodes []*model.PR
	if ok, err := data.get("h0", &nodes); err != nil || !ok || len(nodes) != len(ids) {
		msg := "no answer"
		if err != nil {
			msg = "bad response: " + err.Error()
		}
		return listRows{unread: len(ids), err: &Error{Message: msg}}
	}
	var out listRows
	for i, p := range nodes {
		switch {
		case p == nil || p.Number == 0:
			out.unread++
		case p.State == "" || p.State == "OPEN":
			p.Repo = repos[i]
			out.prs = append(out.prs, p)
		}
	}
	if out.unread > 0 {
		out.err = &Error{Message: fmt.Sprintf("couldn't read %d of %d PRs", out.unread, len(ids))}
	}
	return out
}

// isHeavySearch reports whether these searches are read by the split
// read.
func (c *GitHub) isHeavySearch(key string) bool {
	c.heavyMu.Lock()
	defer c.heavyMu.Unlock()
	at, ok := c.heavySearch[key]
	if ok && clock.Now().Sub(at) >= heavyFor {
		delete(c.heavySearch, key)
		return false
	}
	return ok
}

func (c *GitHub) setHeavySearch(key string, heavy bool) {
	c.heavyMu.Lock()
	defer c.heavyMu.Unlock()
	if !heavy {
		delete(c.heavySearch, key)
		return
	}
	if c.heavySearch == nil {
		c.heavySearch = make(map[string]time.Time)
	}
	if _, ok := c.heavySearch[key]; !ok {
		c.heavySearch[key] = clock.Now()
	}
}

// dropsRows reports whether these searches' last read found PRs keep
// drops: they are read split.
func (c *GitHub) dropsRows(key string) bool {
	c.heavyMu.Lock()
	defer c.heavyMu.Unlock()
	return c.dropSearch[key]
}

func (c *GitHub) setDropsRows(key string, drops bool) {
	c.heavyMu.Lock()
	defer c.heavyMu.Unlock()
	if !drops {
		delete(c.dropSearch, key)
		return
	}
	if c.dropSearch == nil {
		c.dropSearch = make(map[string]bool)
	}
	c.dropSearch[key] = true
}
