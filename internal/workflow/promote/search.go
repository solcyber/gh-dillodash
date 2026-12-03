package promote

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// The promotion PRs are read with one search per tier across every
// promote repo (GitHub's search takes several repo: qualifiers), not
// four searches per repo. The merged PRs are kept between refreshes: a
// refresh searches only what merged since the last search (less
// mergedOverlap), adds it to what it keeps and drops what fell out of
// the lookback. The open PRs into staging come and go, so they are read
// whole every refresh, in one search too.

// mergedKinds are the merged searches: the first tier, staging and
// production.
var mergedKinds = []string{"first", "stage", "prod"}

// mergedOverlap is how far back past the last search a refresh reads
// again: search indexes a merge a little after it lands, and a PR
// merged just before the last search may not have been in it.
const mergedOverlap = time.Hour

// mergedWhole is how often the merged PRs are read whole anyway (and r
// reads them whole at once): an edit to a merged PR's title or body
// (a staging PR that now names its change) shows within it.
const mergedWhole = time.Hour

// keptMerged is one repo's PRs merged into one tier, in the order the
// searches answered them (the most recently updated first), and the
// moment the last search that read them was sent.
type keptMerged struct {
	prs  []*model.PR
	upTo time.Time
}

func keptKey(kind string, repo model.Repo) string { return kind + "|" + repo.String() }

// tierOf is the branch a search kind reads into.
func (w *Workflow) tierOf(kind string) string {
	switch kind {
	case "first":
		return w.cfg.First()
	case "prod":
		return w.cfg.Prod()
	}
	return w.cfg.Stage()
}

// searchSets reads every repo's promotion PRs: the three merged searches
// (whole, or since the last one) and the open one, side by side, each
// across every repo. A repo a search of several repos may have cut short
// is read on its own. errs holds the repos that could not be read (they
// keep their last rows); the error is only ever a rate limit.
func (w *Workflow) searchSets(ctx context.Context, gh ghapi.Client, now, since time.Time) (map[model.Repo]ghapi.PromoteSet, map[model.Repo]error, error) {
	repos := w.cfg.Repos
	w.mu.Lock()
	whole := w.fullAt.IsZero() || now.Sub(w.fullAt) >= mergedWhole
	queries := make([]ghapi.PromoteQuery, 0, len(mergedKinds)+1)
	for _, kind := range mergedKinds {
		q := ghapi.PromoteQuery{Kind: kind, Repos: repos, Base: w.tierOf(kind), Since: since}
		if !whole {
			if from, ok := w.keptFrom(kind); ok && from.After(since) {
				q.Since, q.Exact = from, true
			}
		}
		queries = append(queries, q)
	}
	w.mu.Unlock()
	queries = append(queries, ghapi.PromoteQuery{Kind: "open", Repos: repos, Base: w.cfg.Stage(), Open: true})

	type result struct {
		found ghapi.PromoteFound
		errs  map[model.Repo]error
		err   error
	}
	results := make([]result, len(queries))
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := &results[i]
			defer workflow.Recover(&r.err)
			r.found, r.errs, r.err = w.search(ctx, gh, q)
		}()
	}
	wg.Wait()
	errs := map[model.Repo]error{}
	for _, r := range results {
		if ghapi.IsRateLimit(r.err) {
			return nil, nil, r.err
		}
	}
	for _, r := range results {
		for _, repo := range repos {
			err := r.err
			if err == nil {
				err = r.errs[repo]
			}
			if err != nil && errs[repo] == nil {
				errs[repo] = err
			}
		}
	}
	sets := map[model.Repo]ghapi.PromoteSet{}
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, q := range queries {
		r := results[i]
		if r.err != nil {
			continue
		}
		for _, repo := range repos {
			if r.errs[repo] != nil {
				continue
			}
			set := sets[repo]
			prs := r.found.PRs[repo]
			if q.Kind != "open" {
				prs = w.keep(q, repo, prs, since, now)
			}
			switch q.Kind {
			case "first":
				set.FirstMerged = prs
			case "stage":
				set.StageMerged = prs
			case "prod":
				set.ProdMerged = prs
			default:
				set.StageOpen = prs
			}
			sets[repo] = set
		}
		for _, n := range r.found.Notes {
			for _, repo := range repos {
				if hasRepoNote(n, repo) {
					set := sets[repo]
					set.Notes = append(set.Notes, n)
					sets[repo] = set
				}
			}
		}
	}
	if whole && len(errs) == 0 {
		w.fullAt = now
	}
	return sets, errs, nil
}

// search runs one query, then reads on its own each repo the query may
// have cut short; errs are the repos whose own read failed.
func (w *Workflow) search(ctx context.Context, gh ghapi.Client, q ghapi.PromoteQuery) (ghapi.PromoteFound, map[model.Repo]error, error) {
	found, err := gh.PromoteSearch(ctx, q)
	if err != nil || len(found.Short) == 0 {
		return found, nil, err
	}
	errs := map[model.Repo]error{}
	for _, repo := range found.Short {
		one := q
		one.Repos = []model.Repo{repo}
		f, err := gh.PromoteSearch(ctx, one)
		if err != nil {
			if ghapi.IsRateLimit(err) {
				return found, nil, err
			}
			errs[repo] = err
			continue
		}
		found.PRs[repo] = f.PRs[repo]
		found.Notes = append(found.Notes, f.Notes...)
	}
	return found, errs, nil
}

// hasRepoNote reports whether a search's note is about repo (the
// one-repo searches name it first).
func hasRepoNote(note string, repo model.Repo) bool {
	return strings.HasPrefix(note, "promote: "+repo.Name+": ")
}

// keptFrom (mu held) is where a search since the last one starts: the
// earliest repo's last search, less mergedOverlap; ok is false when a
// repo was never read whole (it needs the lookback).
func (w *Workflow) keptFrom(kind string) (time.Time, bool) {
	var from time.Time
	for _, repo := range w.cfg.Repos {
		k, ok := w.merged[keptKey(kind, repo)]
		if !ok || k.upTo.IsZero() {
			return time.Time{}, false
		}
		if from.IsZero() || k.upTo.Before(from) {
			from = k.upTo
		}
	}
	return from.Add(-mergedOverlap), !from.IsZero()
}

// keep (mu held) lands a merged search's PRs for one repo: a whole read
// replaces what was kept, one since the last puts what it found first
// (a PR it found again replaced) and the rest after, as they were;
// either way the PRs merged before the lookback's day go. It returns
// the kept PRs.
func (w *Workflow) keep(q ghapi.PromoteQuery, repo model.Repo, prs []*model.PR, since, now time.Time) []*model.PR {
	key := keptKey(q.Kind, repo)
	var old []*model.PR
	if k := w.merged[key]; k != nil && q.Exact {
		old = k.prs
	}
	u := since.UTC()
	day := time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
	seen := map[int]bool{}
	out := make([]*model.PR, 0, len(prs)+len(old))
	for _, list := range [][]*model.PR{prs, old} {
		for _, p := range list {
			if seen[p.Number] || (p.MergedAt != nil && p.MergedAt.Before(day)) {
				continue
			}
			seen[p.Number] = true
			out = append(out, p)
		}
	}
	w.merged[key] = &keptMerged{prs: out, upTo: now}
	return out
}
