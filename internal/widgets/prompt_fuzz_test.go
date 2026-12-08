package widgets

import (
	"testing"
	"unicode/utf8"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// clusterEnds is every cluster boundary of s in runes, 0 included.
func clusterEnds(s string) map[int]bool {
	out := map[int]bool{0: true}
	at := 0
	for rest := s; rest != ""; {
		var c string
		c, rest = text.NextCluster(rest)
		at += utf8.RuneCountInString(c)
		out[at] = true
	}
	return out
}

// FuzzPromptEdits: any run of edits keeps the text valid UTF-8 and the
// cursor between clusters, and Backspace and Delete take exactly one
// whole cluster.
func FuzzPromptEdits(f *testing.F) {
	f.Add("café", []byte{2, 2, 0, 1, 3})
	f.Add("🇺🇸🇩🇪", []byte{2, 2, 10, 12, 0})
	f.Add("x👍🏽क्षy", []byte{2, 2, 1, 2, 0, 8, 9})
	f.Add("", []byte{9, 11, 13, 14, 15, 2, 0, 16, 17})
	keys := []Key{
		K("backspace"), K("delete"), K("left"), K("right"), K("home"), K("end"),
		K("ctrl+u"), K("ctrl+k"), K("ctrl+w"),
		R('e'), R('́'), R('\u200d'), R('🇺'), R('👍'), R('\U0001F3FD'), R('क'), R('्'), R(' '),
	}
	f.Fuzz(func(t *testing.T, initial string, ops []byte) {
		if !utf8.ValidString(initial) {
			return // a prompt starts from text the app holds, never broken UTF-8
		}
		p := NewPrompt("> ", initial)
		for i, op := range ops {
			k := keys[int(op)%len(keys)]
			before, pos := p.Text(), p.Pos()
			p.Handle(k)
			now := p.Text()
			if !utf8.ValidString(now) {
				t.Fatalf("step %d (%+v): invalid UTF-8 %q", i, k, now)
			}
			if !clusterEnds(now)[p.Pos()] {
				t.Fatalf("step %d (%+v): cursor %d inside a cluster of %q", i, k, p.Pos(), now)
			}
			if k.Name == "backspace" || k.Name == "delete" {
				ends := clusterEnds(before)
				r := []rune(before)
				a, b := pos, pos
				if k.Name == "backspace" && pos > 0 {
					for a = pos - 1; !ends[a]; a-- {
					}
				}
				if k.Name == "delete" && pos < len(r) {
					for b = pos + 1; !ends[b]; b++ {
					}
				}
				if want := string(r[:a]) + string(r[b:]); now != want {
					t.Fatalf("step %d (%+v) on %q at %d: %q, want %q", i, k, before, pos, now, want)
				}
			}
		}
	})
}
