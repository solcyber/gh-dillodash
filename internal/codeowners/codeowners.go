// Package codeowners reads a CODEOWNERS file the way GitHub does, far
// enough to say whether a path has an owner: the last matching line wins,
// and a line with no owner leaves its paths unowned.
//
// Patterns follow GitHub's subset of gitignore. A leading slash anchors a
// pattern to the repository root, and so does a slash in its middle; a
// pattern with no slash but a trailing one matches at any depth. A
// trailing slash matches a directory and everything under it. * matches
// within one path segment, ** across segments, ? one character. A
// pattern whose last segment is a plain name also covers the files under
// a directory of that name; one whose last segment has a wildcard covers
// only what it matches ("docs/*" is docs' own files, not docs/x/y).
//
// GitHub does not support negation (!), character ranges ([...]) or an
// escaped leading #: Parse refuses a file that uses them, and the caller
// then treats every path as owned (it can't tell).
package codeowners

import (
	"fmt"
	"path"
	"strings"
)

// Paths are where GitHub looks for the file, in its order: the first
// that exists is the one in force.
var Paths = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

// File is a parsed CODEOWNERS file.
type File struct {
	rules []rule
}

type rule struct {
	segs     []string // the pattern split on "/", no empty segments
	anchored bool     // matches from the root only
	dirOnly  bool     // a trailing slash: directories (and what is under them) only
	owned    bool     // the line names at least one owner
}

// Parse reads a CODEOWNERS file. It fails on syntax GitHub would not
// apply the way this package would (negation, ranges, an escaped #), so
// a caller never concludes a path is unowned from a line it misread.
func Parse(data []byte) (*File, error) {
	f := &File{}
	for n, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// a comment after the owners ("path @team # why")
		if i := strings.Index(line, " #"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		fields := strings.Fields(line)
		pat := fields[0]
		switch {
		case strings.HasPrefix(pat, "!"):
			return nil, fmt.Errorf("line %d: negation (%s) is not supported", n+1, pat)
		case strings.ContainsAny(pat, "[]"):
			return nil, fmt.Errorf("line %d: character ranges (%s) are not supported", n+1, pat)
		case strings.HasPrefix(pat, `\`):
			return nil, fmt.Errorf("line %d: an escaped pattern (%s) is not supported", n+1, pat)
		}
		r := rule{owned: len(fields) > 1}
		r.dirOnly = strings.HasSuffix(pat, "/")
		trimmed := strings.Trim(pat, "/")
		// a slash at the start or in the middle anchors; a trailing one
		// alone does not
		r.anchored = strings.HasPrefix(pat, "/") || strings.Contains(trimmed, "/")
		if trimmed == "" {
			// "/" alone: the whole repository
			trimmed = "**"
			r.anchored, r.dirOnly = true, false
		}
		for _, s := range strings.Split(trimmed, "/") {
			if s == "" {
				return nil, fmt.Errorf("line %d: empty path segment in %s", n+1, pat)
			}
			if _, err := path.Match(s, ""); err != nil {
				return nil, fmt.Errorf("line %d: bad pattern %s: %v", n+1, pat, err)
			}
			r.segs = append(r.segs, s)
		}
		f.rules = append(f.rules, r)
	}
	return f, nil
}

// Owned reports whether p (a repository path, no leading slash) has an
// owner: the last line that matches it names one. A path no line
// matches has none.
func (f *File) Owned(p string) bool {
	if f == nil {
		return false
	}
	segs := strings.Split(strings.Trim(p, "/"), "/")
	for i := len(f.rules) - 1; i >= 0; i-- {
		if f.rules[i].matches(segs) {
			return f.rules[i].owned
		}
	}
	return false
}

// matches reports whether the rule covers the file whose path is segs:
// the file itself, or any directory it sits in. A pattern whose last
// segment has a wildcard ("docs/*", "*.md") covers what it matches and
// not what is under a directory it matches: GitHub's "docs/*" matches
// docs/a.md and not docs/build/b.md.
func (r rule) matches(segs []string) bool {
	last := r.segs[len(r.segs)-1]
	wildLast := last != "**" && strings.ContainsAny(last, "*?")
	for k := len(segs); k >= 1; k-- {
		isDir := k < len(segs)
		if r.dirOnly && !isDir {
			continue
		}
		if isDir && wildLast && !r.dirOnly {
			continue
		}
		prefix := segs[:k]
		if r.anchored {
			if glob(r.segs, prefix) {
				return true
			}
			continue
		}
		// unanchored: the pattern may start at any depth
		for start := 0; start < k; start++ {
			if glob(r.segs, prefix[start:]) {
				return true
			}
		}
	}
	return false
}

// glob matches pattern segments against path segments; ** matches zero
// or more whole segments.
func glob(ps, ss []string) bool {
	if len(ps) == 0 {
		return len(ss) == 0
	}
	if ps[0] == "**" {
		for i := 0; i <= len(ss); i++ {
			if glob(ps[1:], ss[i:]) {
				return true
			}
		}
		return false
	}
	if len(ss) == 0 {
		return false
	}
	if ok, _ := path.Match(ps[0], ss[0]); !ok {
		return false
	}
	return glob(ps[1:], ss[1:])
}
