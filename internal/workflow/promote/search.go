package promote

import (
	"context"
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

// searchSets reads every repo's promotion PRs: the merged searches and
// the open one, side by side, each across every repo. A repo is read
// whole when it never was, after its last whole read failed, every
// mergedWhole and after a Flush; the others ask only what merged since
// their last search, in searches of their own, so one repo that keeps
// failing does not cost the others their short reads. A repo a search
// of several repos cut short is read on its own. errs holds the repos
// that could not be read (they keep their last rows, with a warning);
// the error is only ever a rate limit.
func (w *Workflow) searchSets(ctx context.Context, gh ghapi.Client, now, since time.Time) (map[model.Repo]ghapi.PromoteSet, map[model.Repo]error, error) {
	repos := w.cfg.Repos
	w.mu.Lock()
	var whole, delta []model.Repo
	for _, repo := range repos {
		if at, ok := w.fullAt[repo]; ok && now.Sub(at) < mergedWhole && w.keptAll(repo) {
			delta = append(delta, repo)
		} else {
			whole = append(whole, repo)
		}
	}
	queries := make([]ghapi.PromoteQuery, 0, 2*len(mergedKinds)+1)
	for _, kind := range mergedKinds {
		if len(whole) > 0 {
			queries = append(queries, ghapi.PromoteQuery{Kind: kind, Repos: whole, Base: w.tierOf(kind), Since: since})
		}
		if len(delta) > 0 {
			q := ghapi.PromoteQuery{Kind: kind, Repos: delta, Base: w.tierOf(kind), Since: since}
			if from := w.keptFrom(kind, delta); from.After(since) {
				q.Since, q.Exact = from, true
			}
			queries = append(queries, q)
		}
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
	for _, r := range results {
		if ghapi.IsRateLimit(r.err) {
			return nil, nil, r.err
		}
	}
	errs := map[model.Repo]error{}
	for i, r := range results {
		for _, repo := range queries[i].Repos {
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
		for _, repo := range q.Repos {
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
			set.Notes = append(set.Notes, r.found.Notes[repo]...)
			sets[repo] = set
		}
	}
	for _, repo := range whole {
		if errs[repo] == nil {
			w.fullAt[repo] = now
		}
	}
	return sets, errs, nil
}

// shortWorkers bounds the one-repo reads of a cut-short search.
const shortWorkers = 4

// search runs one query, then reads on its own each repo the query cut
// short, a few at a time; errs are the repos whose own read failed.
func (w *Workflow) search(ctx context.Context, gh ghapi.Client, q ghapi.PromoteQuery) (ghapi.PromoteFound, map[model.Repo]error, error) {
	found, err := gh.PromoteSearch(ctx, q)
	if err != nil || len(found.Short) == 0 {
		return found, nil, err
	}
	if found.Notes == nil {
		found.Notes = map[model.Repo][]string{}
	}
	ones := make([]ghapi.PromoteFound, len(found.Short))
	oneErrs := make([]error, len(found.Short))
	slots := make(chan struct{}, shortWorkers)
	var wg sync.WaitGroup
	for i, repo := range found.Short {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			defer workflow.Recover(&oneErrs[i])
			one := q
			one.Repos = []model.Repo{repo}
			ones[i], oneErrs[i] = gh.PromoteSearch(ctx, one)
		}()
	}
	wg.Wait()
	errs := map[model.Repo]error{}
	for i, repo := range found.Short {
		if err := oneErrs[i]; err != nil {
			if ghapi.IsRateLimit(err) {
				return found, nil, err
			}
			errs[repo] = err
			continue
		}
		found.PRs[repo] = ones[i].PRs[repo]
		found.Notes[repo] = append(found.Notes[repo], ones[i].Notes[repo]...)
	}
	return found, errs, nil
}

// keptAll (mu held) reports whether every merged search of repo has a
// read kept.
func (w *Workflow) keptAll(repo model.Repo) bool {
	for _, kind := range mergedKinds {
		if k, ok := w.merged[keptKey(kind, repo)]; !ok || k.upTo.IsZero() {
			return false
		}
	}
	return true
}

// keptFrom (mu held) is where a search of repos since the last one
// starts: the earliest repo's last search, less mergedOverlap.
func (w *Workflow) keptFrom(kind string, repos []model.Repo) time.Time {
	var from time.Time
	for _, repo := range repos {
		k := w.merged[keptKey(kind, repo)]
		if from.IsZero() || k.upTo.Before(from) {
			from = k.upTo
		}
	}
	return from.Add(-mergedOverlap)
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
