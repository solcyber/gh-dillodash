// Package hygiene keeps a private deployment's names out of this public
// repository. A Matcher holds keyed hashes (HMAC-SHA256) of the terms a
// maintainer must never see published: a repository, a login, a domain, a
// person's name. The plaintext list, and the key, live with the
// maintainers; this repository carries only the hashes, so the list can't
// be read back, and without the key a guessed name can't be checked
// against it either.
//
// The same matcher runs over the tree (the hygiene test), the text inside
// images and PDFs, and the title, body and commit messages of a pull
// request (cmd/scan in CI).
package hygiene

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"regexp"
	"strings"
)

// KeyEnv is the environment variable holding the key (hex, or any
// string, used as it is when it is not hex).
const KeyEnv = "DILLODASH_HYGIENE_KEY"

// RequiredEnv, set to 1 (the CI hygiene job does), makes a missing key
// a failure instead of a skip.
const RequiredEnv = "DILLODASH_HYGIENE_REQUIRED"

//go:embed denylist.txt
var denylistText string

// Denylist is the embedded hash list: one lowercase hex HMAC per line;
// blank lines and lines starting with # are ignored.
func Denylist() []string { return ParseList(denylistText) }

// ParseList reads a hash list.
func ParseList(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		out = append(out, strings.ToLower(l))
	}
	return out
}

// Key decodes the key's text: hex when it is hex, else its bytes.
func Key(s string) []byte {
	s = strings.TrimSpace(s)
	if b, err := hex.DecodeString(s); err == nil && len(b) > 0 {
		return b
	}
	return []byte(s)
}

// Normalize is how a term and a candidate are compared: lowercase, the
// spaces collapsed.
func Normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// Hash is a term's entry in the list.
func Hash(key []byte, term string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(Normalize(term)))
	return hex.EncodeToString(m.Sum(nil))
}

// Matcher finds listed terms in text.
type Matcher struct {
	key   []byte
	deny  map[string]bool
	cache map[string][]string
}

// NewMatcher is a matcher for the hashes under key.
func NewMatcher(key []byte, hashes []string) *Matcher {
	m := &Matcher{key: key, deny: map[string]bool{}, cache: map[string][]string{}}
	for _, h := range hashes {
		m.deny[strings.ToLower(h)] = true
	}
	return m
}

var (
	// tokenRE is a run of word characters with the joiners a name is
	// written with: a path, a login, a domain, a hyphenated name.
	tokenRE = regexp.MustCompile(`[a-z0-9][a-z0-9_.@/-]*`)
	// wordRE is a word inside a token.
	wordRE = regexp.MustCompile(`[a-z0-9]+`)
)

const (
	minSub   = 6  // shorter terms match only as a whole word or token
	maxSub   = 48 // longest substring tried
	maxWords = 4  // longest phrase tried
)

// Line is the hashes of the listed terms in a line, one per hit, in the
// order found (a term twice is two hits).
func (m *Matcher) Line(line string) []string {
	lower := strings.ToLower(line)
	var hits []string
	for _, tok := range tokenRE.FindAllString(lower, -1) {
		hits = append(hits, m.token(strings.TrimRight(tok, "./-_@"))...)
	}
	// phrases: up to maxWords consecutive words, joined by one space
	words := wordRE.FindAllString(lower, -1)
	for i := range words {
		for n := 2; n <= maxWords && i+n <= len(words); n++ {
			if h := Hash(m.key, strings.Join(words[i:i+n], " ")); m.deny[h] {
				hits = append(hits, h)
			}
		}
	}
	return hits
}

// token is the hits in one token: the token itself, each word of it,
// each run of its words with their joiners, and every substring of
// minSub..maxSub runes. Each distinct hit counts once per token.
func (m *Matcher) token(tok string) []string {
	if tok == "" {
		return nil
	}
	if h, ok := m.cache[tok]; ok {
		return h
	}
	found := map[string]bool{}
	var hits []string
	try := func(s string) {
		if s == "" {
			return
		}
		if h := Hash(m.key, s); m.deny[h] && !found[h] {
			found[h] = true
			hits = append(hits, h)
		}
	}
	try(tok)
	for _, w := range wordRE.FindAllString(tok, -1) {
		try(w)
	}
	r := []rune(tok)
	for l := minSub; l <= maxSub && l < len(r); l++ {
		for i := 0; i+l <= len(r); i++ {
			try(string(r[i : i+l]))
		}
	}
	m.cache[tok] = hits
	return hits
}

// Hit is a listed term found at a place.
type Hit struct {
	Line int    // 1-based; 0 for a hit with no line (image metadata)
	Hash string // the list entry
}

// Text is every hit in a text, line by line. Every line is read, however
// long (a minified file is one line): a scanner with a line limit would
// stop at the first longer one and pass the rest unread.
func (m *Matcher) Text(data []byte) []Hit {
	var out []Hit
	for n := 1; len(data) > 0; n++ {
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		data = rest
		for _, h := range m.Line(string(bytes.TrimSuffix(line, []byte("\r")))) {
			out = append(out, Hit{Line: n, Hash: h})
		}
	}
	return out
}

// ---- text inside binary files ----

var (
	streamRE    = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	printableRE = regexp.MustCompile(`[\x20-\x7e]{4,}`)
)

// ---- structural shapes (no key needed) ----

// Structural are the shapes that never belong in the public repo: a
// decision-record number, a secret reference, a token.
var Structural = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\badr[ _-]?[0-9]{3,4}\b`),
	regexp.MustCompile(`op:/{2}`), // written so this line does not match itself
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{22,}`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36}\b`),
}

// ---- commit identity trailers ----

// identityTrailer is a trailer that names a GitHub account by its noreply
// address, as GitHub writes on a squash merge (Co-authored-by) or a
// sign-off does: a name of at most 64 characters, then the address and
// nothing else. The account is public on the commit itself, so a scan of
// commit messages blanks these lines rather than report the login in them.
var identityTrailer = regexp.MustCompile(`(?i)^(co-authored-by|signed-off-by): [^<>\n]{1,64}<[0-9]+\+[a-z0-9-]+(\[bot\])?@users\.noreply\.github\.com>$`)

// trailerLine is any git trailer ("Token: value", no leading space).
var trailerLine = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*: \S`)

// StripIdentityTrailers blanks the identity trailers in text and keeps the
// line count, so a hit's line number still points at the original line.
// Only a trailer block counts: a paragraph whose every line is a trailer,
// as git defines one. A trailer-shaped line inside prose, or a paragraph
// that mixes prose and trailers, is scanned whole, so the same login, or
// any other word, anywhere else still counts.
func StripIdentityTrailers(text string) string {
	lines := strings.Split(text, "\n")
	for start := 0; start < len(lines); {
		end := start
		for end < len(lines) && strings.TrimSpace(lines[end]) != "" {
			end++
		}
		block := end > start
		for i := start; i < end && block; i++ {
			block = trailerLine.MatchString(strings.TrimSuffix(lines[i], "\r"))
		}
		if block {
			for i := start; i < end; i++ {
				if identityTrailer.MatchString(strings.TrimSuffix(lines[i], "\r")) {
					lines[i] = ""
				}
			}
		}
		start = end + 1
	}
	return strings.Join(lines, "\n")
}
