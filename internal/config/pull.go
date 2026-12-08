package config

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// Source is where a pulled config came from, recorded in a header at the
// top of the installed file so `gh dillodash config pull` (no argument)
// can refresh it and `config check` can say whether it is current.
type Source struct {
	Repo model.Repo
	Path string    // file path inside the repo (default "config.toml")
	SHA  string    // the blob sha GitHub reported when it was pulled
	At   time.Time // when it was pulled
	// Host is the GitHub host it was pulled from; "" in a stamp written
	// before hosts were recorded (the default host then).
	Host string
	// Body is the installed body's blob sha when it is not SHA: the
	// repo's file began with a header of its own, which is not
	// installed. StampPulled derives it; "" otherwise.
	Body string
}

// defaultPullPath is the file pulled when a spec names only the repo.
const defaultPullPath = "config.toml"

// Spec is "owner/repo:path".
func (s Source) Spec() string { return s.Repo.String() + ":" + s.Path }

// Same reports whether o is the same file as s: the same spec, on the
// same host when both name one.
func (s Source) Same(o Source) bool {
	if s.Spec() != o.Spec() {
		return false
	}
	return s.Host == "" || o.Host == "" || strings.EqualFold(s.Host, o.Host)
}

// Where is the spec, with the host when one is recorded:
// "ghe.example.com acme/x:config.toml".
func (s Source) Where() string {
	if s.Host == "" {
		return s.Spec()
	}
	return s.Host + " " + s.Spec()
}

// ParseSpec reads "owner/repo" or "owner/repo:path/in/repo.toml".
func ParseSpec(spec string) (Source, error) {
	spec = strings.TrimSpace(spec)
	repoPart, path := spec, defaultPullPath
	if i := strings.IndexByte(spec, ':'); i >= 0 {
		repoPart, path = spec[:i], strings.Trim(spec[i+1:], "/")
	}
	repo, ok := model.ParseRepo(repoPart)
	if !ok {
		return Source{}, fmt.Errorf("%q is not owner/repo or owner/repo:path", spec)
	}
	if path == "" || strings.Contains(path, "..") {
		return Source{}, fmt.Errorf("%q: the path must be a file inside the repo", spec)
	}
	return Source{Repo: repo, Path: path}, nil
}

const (
	headerPrefix = "# dillodash: pulled from "
	headerHint   = "# refresh with: gh dillodash config pull"
)

// DefaultHost is the host a stamp with no " via HOST" was pulled from.
const DefaultHost = "github.com"

// headerRE reads the first header line; " via HOST" and " body SHA" are
// optional, so a stamp written before they existed still parses.
var headerRE = regexp.MustCompile(`^# dillodash: pulled from (\S+) @ ([0-9a-f]{7,40}) on (\S+)(?: via (\S+))?(?: body ([0-9a-f]{40}))?$`)

// Stamp prefixes body with the source header (replacing an existing one).
func Stamp(s Source, body []byte) []byte {
	s.Body = ""
	return stamp(s, StripHeader(body))
}

// StampPulled is Stamp for the file as the repo serves it. When that file
// begins with a header of its own, the header is not installed, so the
// installed body is not the blob s.SHA names: the stamp records the
// body's own sha too, and Edited compares like with like.
func StampPulled(s Source, raw []byte) []byte {
	body := StripHeader(raw)
	s.Body = ""
	if len(body) != len(raw) {
		s.Body = blobSHA(body)
	}
	return stamp(s, body)
}

func stamp(s Source, body []byte) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s%s @ %s on %s", headerPrefix, s.Spec(), s.SHA, s.At.UTC().Format(time.RFC3339))
	if s.Host != "" && !strings.EqualFold(s.Host, DefaultHost) {
		// github.com is what a stamp without a host means: leaving it out
		// keeps the line the one releases before 2.19 read
		fmt.Fprintf(&b, " via %s", s.Host)
	}
	if s.Body != "" {
		fmt.Fprintf(&b, " body %s", s.Body)
	}
	fmt.Fprintf(&b, "\n%s\n", headerHint)
	b.Write(body)
	return b.Bytes()
}

// StripHeader removes the source header, if any.
func StripHeader(data []byte) []byte {
	if !bytes.HasPrefix(data, []byte(headerPrefix)) {
		return data
	}
	lines := bytes.SplitN(data, []byte("\n"), 3)
	if len(lines) >= 2 && string(lines[1]) == headerHint {
		if len(lines) == 3 {
			return lines[2]
		}
		return nil
	}
	if len(lines) >= 2 {
		return bytes.Join(lines[1:], []byte("\n"))
	}
	return nil
}

// ParseSource reads the source header from an installed config.
func ParseSource(data []byte) (Source, bool) {
	first, _, _ := bytes.Cut(data, []byte("\n"))
	m := headerRE.FindStringSubmatch(strings.TrimRight(string(first), "\r"))
	if m == nil {
		return Source{}, false
	}
	src, err := ParseSpec(m[1])
	if err != nil {
		return Source{}, false
	}
	src.SHA, src.Host, src.Body = m[2], m[4], m[5]
	if t, err := time.Parse(time.RFC3339, m[3]); err == nil {
		src.At = t
	}
	return src, true
}

// Edited reports whether an installed, stamped config was changed by
// hand since it was pulled: its body's git blob sha no longer matches
// the one its stamp records (the body's own when the stamp has one,
// else the pulled blob's). An unstamped file is not "edited" (it was
// never pulled).
func Edited(installed []byte) bool {
	src, ok := ParseSource(installed)
	if !ok || src.SHA == "" {
		return false
	}
	want := src.SHA
	if src.Body != "" {
		want = src.Body
	}
	return blobSHA(StripHeader(installed)) != want
}

// blobSHA is git's blob id for data (git hash-object), the sha GitHub
// reports for a file's contents.
func blobSHA(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// Backup keeps a copy of path before an overwrite, when the file
// exists, and returns the copy's path ("" when there was nothing). The
// first copy is path.bak; when that exists the copy is stamped
// (path.bak.20261109T153000Z), and a second copy in the same second
// gets a counter (path.bak.20261109T153000Z.1), so an overwrite never
// replaces an earlier backup.
func Backup(path string, now time.Time) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	dst := path + ".bak"
	if exists(dst) {
		stamped := path + ".bak." + now.UTC().Format("20060102T150405Z")
		dst = stamped
		for n := 1; exists(dst); n++ {
			dst = fmt.Sprintf("%s.%d", stamped, n)
		}
	}
	return dst, WriteFileAtomic(dst, data, 0o600)
}

// exists reports whether anything is at path (a dangling link counts).
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
