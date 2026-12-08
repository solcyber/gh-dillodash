// Command scan runs the hygiene checks over text that is not in the tree:
// a pull request's title and body, commit messages. It reads stdin (or
// the files named) and exits 1 on a hit, printing only where it is and a
// hash prefix, never the text (2 is a usage error, a missing required key
// or a source it could not read):
//
//	git log --format=%B%n base..head | go run ./internal/hygiene/cmd/scan -trailers -name "commit messages"
//
// -trailers blanks the identity trailers GitHub writes on a merge
// (Co-authored-by with a noreply address, in a trailer block: %B%n keeps
// one commit's trailers apart from the next commit's subject) before the
// denylist scan: the account is already public on the commit, and the
// same login anywhere else still counts. The structural checks see the
// text as it is.
//
// -quiet reports only how many hits each source has: for a public log,
// where a line number and a hash prefix would tie a public word to an
// entry of the (public) hashed list. Reproduce a hit locally with the key.
//
// Without $DILLODASH_HYGIENE_KEY only the structural shapes are checked,
// unless $DILLODASH_HYGIENE_REQUIRED=1, which makes it fail.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/hygiene"
)

func main() {
	os.Exit(run(os.Args, os.Stdin, os.Stdout, os.Stderr))
}

// denylist is the hash list a key is checked against (tests swap it).
var denylist = hygiene.Denylist

// run is the command: args[0] is the program's name, the key and its
// requirement come from the environment. It returns the exit status:
// 0 clean, 1 a hit, 2 a usage error, a missing required key or an
// unreadable source.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "stdin", "what the text is, for the report")
	trailers := fs.Bool("trailers", false, "skip Co-authored-by/Signed-off-by trailers with a GitHub noreply address (commit messages)")
	quiet := fs.Bool("quiet", false, "report hit counts only: no line numbers or hash prefixes (public logs)")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0 // -h: the usage, as flag.ExitOnError does
		}
		return 2
	}
	var m *hygiene.Matcher
	if key := strings.TrimSpace(os.Getenv(hygiene.KeyEnv)); key != "" {
		m = hygiene.NewMatcher(hygiene.Key(key), denylist())
	} else if os.Getenv(hygiene.RequiredEnv) == "1" {
		fmt.Fprintf(stderr, "scan: %s is not set and %s=1\n", hygiene.KeyEnv, hygiene.RequiredEnv)
		return 2
	} else {
		fmt.Fprintf(stderr, "scan: %s is not set: structural checks only\n", hygiene.KeyEnv)
	}
	sources := map[string]io.Reader{*name: stdin}
	order := []string{*name}
	if fs.NArg() > 0 {
		sources, order = map[string]io.Reader{}, nil
		for _, p := range fs.Args() {
			f, err := os.Open(p)
			if err != nil {
				fmt.Fprintf(stderr, "scan: %v\n", err)
				return 2
			}
			defer f.Close()
			sources[p] = f
			order = append(order, p)
		}
	}
	bad := 0
	for _, src := range order {
		data, err := io.ReadAll(sources[src])
		if err != nil {
			fmt.Fprintf(stderr, "scan: %s: %v\n", src, err)
			return 2
		}
		hits := 0
		for n, line := range strings.Split(string(data), "\n") {
			for _, re := range hygiene.Structural {
				if re.MatchString(line) {
					if !*quiet {
						fmt.Fprintf(stdout, "%s:%d: matches %s\n", src, n+1, re)
					}
					hits++
				}
			}
		}
		if m != nil {
			text := data
			if *trailers {
				text = []byte(hygiene.StripIdentityTrailers(string(data)))
			}
			for _, h := range m.Text(text) {
				if !*quiet {
					fmt.Fprintf(stdout, "%s:%d: private term (hash %s…)\n", src, h.Line, h.Hash[:12])
				}
				hits++
			}
		}
		if *quiet && hits > 0 {
			fmt.Fprintf(stdout, "%s: %d hit(s)\n", src, hits)
		}
		bad += hits
	}
	if bad > 0 {
		fmt.Fprintf(stdout, "%d hit(s); write it in the fictional vocabulary (see CONTRIBUTING)\n", bad)
		return 1
	}
	return 0
}
