// Command scan runs the hygiene checks over text that is not in the tree:
// a pull request's title and body, commit messages. It reads stdin (or
// the files named) and exits 1 on a hit, printing only where it is and a
// hash prefix, never the text:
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
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/hygiene"
)

func main() {
	name := flag.String("name", "stdin", "what the text is, for the report")
	trailers := flag.Bool("trailers", false, "skip Co-authored-by/Signed-off-by trailers with a GitHub noreply address (commit messages)")
	quiet := flag.Bool("quiet", false, "report hit counts only: no line numbers or hash prefixes (public logs)")
	flag.Parse()
	var m *hygiene.Matcher
	if key := strings.TrimSpace(os.Getenv(hygiene.KeyEnv)); key != "" {
		m = hygiene.NewMatcher(hygiene.Key(key), hygiene.Denylist())
	} else if os.Getenv(hygiene.RequiredEnv) == "1" {
		fmt.Fprintf(os.Stderr, "scan: %s is not set and %s=1\n", hygiene.KeyEnv, hygiene.RequiredEnv)
		os.Exit(2)
	} else {
		fmt.Fprintf(os.Stderr, "scan: %s is not set: structural checks only\n", hygiene.KeyEnv)
	}
	sources := map[string]io.Reader{*name: os.Stdin}
	order := []string{*name}
	if flag.NArg() > 0 {
		sources, order = map[string]io.Reader{}, nil
		for _, p := range flag.Args() {
			f, err := os.Open(p)
			if err != nil {
				fmt.Fprintf(os.Stderr, "scan: %v\n", err)
				os.Exit(2)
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
			fmt.Fprintf(os.Stderr, "scan: %s: %v\n", src, err)
			os.Exit(2)
		}
		hits := 0
		for n, line := range strings.Split(string(data), "\n") {
			for _, re := range hygiene.Structural {
				if re.MatchString(line) {
					if !*quiet {
						fmt.Printf("%s:%d: matches %s\n", src, n+1, re)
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
					fmt.Printf("%s:%d: private term (hash %s…)\n", src, h.Line, h.Hash[:12])
				}
				hits++
			}
		}
		if *quiet && hits > 0 {
			fmt.Printf("%s: %d hit(s)\n", src, hits)
		}
		bad += hits
	}
	if bad > 0 {
		fmt.Printf("%d hit(s); write it in the fictional vocabulary (see CONTRIBUTING)\n", bad)
		os.Exit(1)
	}
}
