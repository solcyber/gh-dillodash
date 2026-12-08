package releasepr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// cacheFile is the on-disk shape of the discovery cache.
type cacheFile struct {
	At    float64  `json:"at"`
	Org   string   `json:"org"`
	Repos []string `json:"repos"`
}

// discoverRetry is how long a discovery that failed, or could not read
// every repo's rulesets, waits before it is tried again: a broken read
// should not cost the org's repo list and a rulesets read per repo on
// every refresh.
const discoverRetry = 10 * time.Minute

// repoNames is the enrolled repos: the config's list, or discovery (the
// org's repos, each one's rulesets) cached in memory and on disk for
// DiscoverTTLSecs. A failed discovery keeps the last list, warns, and
// waits discoverRetry before it tries again; a repo whose rulesets
// could not be read is left out (or kept, when the last list had it)
// with a warning, and the rest are enrolled.
func (w *Workflow) repoNames(ctx context.Context, gh ghapi.Client, now time.Time) ([]model.Repo, string) {
	if !w.cfg.Auto {
		return append([]model.Repo(nil), w.cfg.Repos...), ""
	}
	ttl := time.Duration(w.cfg.DiscoverTTLSecs) * time.Second
	if w.repoCache != nil && now.Sub(w.repoAt) < ttl {
		return append([]model.Repo(nil), w.repoCache...), w.repoWarn
	}
	if now.Before(w.repoRetry) {
		return append([]model.Repo(nil), w.repoCache...), w.repoWarn
	}
	if cached, ok := LoadCache(w.cfg.Cache, w.org, ttl, now); ok {
		w.repoCache, w.repoAt, w.repoWarn = cached, now, ""
		return append([]model.Repo(nil), cached...), ""
	}
	found, failed, err := w.discover(ctx, gh)
	if err != nil {
		warn := "release repos not discovered: " + err.Error()
		if ctx.Err() == nil {
			// a refresh cut short is not a failed discovery: the next
			// one tries again
			w.repoRetry, w.repoWarn = now.Add(discoverRetry), warn
		}
		return append([]model.Repo(nil), w.repoCache...), warn
	}
	if len(failed) > 0 {
		// the repos read are enrolled; one the last list had stays
		// enrolled while its rulesets cannot be read. Not saved: the
		// discovery runs again in discoverRetry.
		had := map[model.Repo]bool{}
		for _, r := range w.repoCache {
			had[r] = true
		}
		for _, name := range failed {
			if r := (model.Repo{Owner: w.org, Name: name}); had[r] {
				found = append(found, r)
			}
		}
		sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
		w.repoCache, w.repoAt = found, now
		w.repoRetry = now.Add(discoverRetry)
		if ttl > discoverRetry {
			w.repoAt = now.Add(discoverRetry - ttl)
		}
		w.repoWarn = fmt.Sprintf("the rulesets of %d repos could not be read (%s): they are not discovered as release repos", len(failed), strings.Join(failed, ", "))
		return append([]model.Repo(nil), found...), w.repoWarn
	}
	w.repoCache, w.repoAt, w.repoWarn = found, now, ""
	SaveCache(w.cfg.Cache, w.org, found, now)
	return append([]model.Repo(nil), found...), ""
}

// discover lists the org's repos and reads each non-archived one's
// rulesets. A repo whose rulesets could not be read is skipped and named
// in failed; a rate limit, or the repo list, fails the discovery.
func (w *Workflow) discover(ctx context.Context, gh ghapi.Client) ([]model.Repo, []string, error) {
	if w.org == "" {
		return nil, nil, errors.New("no org to discover release repos in")
	}
	repos, err := gh.OrgRepos(ctx, w.org)
	if err != nil {
		return nil, nil, err
	}
	// one rulesets read per repo, eight at a time, so an org of a few
	// dozen repos does not hold up the first refresh
	byName := map[string][]model.Ruleset{}
	var failed []string
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(8)
	for _, r := range repos {
		if r.Archived {
			continue
		}
		name := r.Name
		g.Go(func() error {
			rs, err := gh.Rulesets(gctx, model.Repo{Owner: w.org, Name: name})
			if err != nil {
				if ghapi.IsRateLimit(err) || ctx.Err() != nil {
					return fmt.Errorf("%s rulesets: %w", name, err)
				}
				mu.Lock()
				failed = append(failed, name)
				mu.Unlock()
				return nil
			}
			mu.Lock()
			byName[name] = rs
			mu.Unlock()
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, nil, err
	}
	sort.Strings(failed)
	return ReposFrom(w.org, w.cfg.Ruleset, repos, byName), failed, nil
}

// ReposFrom is the enrolled repos: not archived, and a ruleset named
// ruleset applies (org or repo sourced). Sorted by name.
func ReposFrom(org, ruleset string, repos []model.RepoListing, rulesets map[string][]model.Ruleset) []model.Repo {
	var out []model.Repo
	for _, r := range repos {
		if r.Archived {
			continue
		}
		for _, rs := range rulesets[r.Name] {
			if rs.Name == ruleset {
				out = append(out, model.Repo{Owner: org, Name: r.Name})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// LoadCache reads the discovery cache while it is younger than ttl and
// was written for org; ok is false otherwise.
func LoadCache(path, org string, ttl time.Duration, now time.Time) ([]model.Repo, bool) {
	if path == "" {
		return nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var data cacheFile
	if err := json.Unmarshal(raw, &data); err != nil || data.Repos == nil {
		return nil, false
	}
	if data.Org != "" && org != "" && data.Org != org {
		return nil, false
	}
	at := time.Unix(0, int64(data.At*float64(time.Second)))
	if now.Sub(at) > ttl {
		return nil, false
	}
	out := make([]model.Repo, 0, len(data.Repos))
	for _, s := range data.Repos {
		if r, ok := model.ParseRepo(s); ok {
			out = append(out, r)
		} else if org != "" && s != "" {
			out = append(out, model.Repo{Owner: org, Name: s})
		}
	}
	return out, true
}

// SaveCache writes the discovery cache (0600; a failure is silent: the
// next refresh discovers again).
func SaveCache(path, org string, repos []model.Repo, now time.Time) {
	if path == "" {
		return
	}
	names := make([]string, 0, len(repos))
	for _, r := range repos {
		names = append(names, r.String())
	}
	sort.Strings(names)
	raw, err := json.Marshal(cacheFile{At: float64(now.UnixNano()) / float64(time.Second), Org: org, Repos: names})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0o600)
}
