package ui

import (
	"context"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/solcyber/gh-dillodash/internal/demo"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// oldTrimRight and oldUnmark are the row helpers as they were, each a
// copy of the row.
func oldTrimRight(segs []text.Seg) []text.Seg {
	out := append([]text.Seg(nil), segs...)
	for len(out) > 0 {
		last := &out[len(out)-1]
		if t := strings.TrimRight(last.Text, " "); t != "" {
			last.Text = t
			break
		}
		out = out[:len(out)-1]
	}
	return out
}

func oldUnmark(segs []text.Seg) []text.Seg {
	out := make([]text.Seg, len(segs))
	for i, s := range segs {
		s.Extra &^= text.Cols
		out[i] = s
	}
	return out
}

// TestTrimUnmarkMatchesOld: trimmedWidth and trimUnmark give what
// measuring and drawing the copied, trimmed, unmarked row gave, and
// leave the row they read alone.
func TestTrimUnmarkMatchesOld(t *testing.T) {
	texts := []string{"", " ", "   ", "#12", "  title  ", "▐chip▌", "日本 ", "a\t "}
	rnd := rand.New(rand.NewPCG(5, 9))
	for trial := 0; trial < 5000; trial++ {
		var segs []text.Seg
		for i, n := 0, rnd.IntN(7); i < n; i++ {
			segs = append(segs, text.Seg{Text: texts[rnd.IntN(len(texts))], Style: "s", Extra: text.Attr(rnd.IntN(64))})
		}
		before := append([]text.Seg(nil), segs...)
		if got, want := trimmedWidth(segs), text.SegsWidth(oldTrimRight(segs)); got != want {
			t.Fatalf("trimmedWidth(%q) = %d, want %d", segs, got, want)
		}
		got, want := trimUnmark(segs), oldUnmark(oldTrimRight(segs))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("trimUnmark(%q):\n got %q\nwant %q", segs, got, want)
		}
		if !reflect.DeepEqual(segs, before) {
			t.Fatalf("trimUnmark changed its input: %q, was %q", segs, before)
		}
	}
}

// TestRenderWrappedMatchesRender: a whole frame written through the
// theme's run wrappers is byte for byte the frame rendered run by run,
// for the list, the detail and the help, in every color tier and in
// subdued mode.
func TestRenderWrappedMatchesRender(t *testing.T) {
	oldMotion := fx.Motion
	t.Cleanup(func() {
		fx.Motion = oldMotion
		glyphs.Use(glyphs.Unicode)
		fx.SetSubdued(false)
		theme.Setup(colorprofile.NoTTY, false)
	})
	fx.Motion = "full"
	cfg := demo.Config()
	wf, err := workflow.Load(cfg, cfg.Reviews.Repos)
	if err != nil {
		t.Fatal(err)
	}
	for _, gs := range []glyphs.Set{glyphs.Unicode, glyphs.ASCII} {
		glyphs.Use(gs)
		for _, prof := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.Ascii} {
			for _, sub := range []bool{false, true} {
				theme.Setup(prof, false)
				fx.SetSubdued(sub)
				for _, keys := range [][]string{nil, {"enter"}, {"?"}} {
					m := New(context.Background(), Options{Config: cfg, GH: demo.Client(), Workflows: wf, Me: demo.Me, Host: "github.com", Version: "test"})
					msgs := make(chan tea.Msg, 256)
					m.sendFn = func(msg tea.Msg) { msgs <- msg }
					m.tp = &testPrompter{OpenURL: func(string) bool { return true }, Copy: func(string) string { return "" }}
					m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
					m.Init()
					if err := settle(m, msgs, 10e9); err != nil {
						t.Fatal(err)
					}
					for _, k := range keys {
						m.Update(keyMsg(k))
						if err := settle(m, msgs, 10e9); err != nil {
							t.Fatal(err)
						}
					}
					m.View() // draws m.canvas
					m.mu.Lock()
					c := m.canvas
					got, want := c.RenderWrapped(render, theme.RunWrap), c.Render(render)
					m.mu.Unlock()
					if prof == colorprofile.TrueColor && !strings.Contains(got, "\x1b[") {
						t.Fatalf("%s %v: a true-color frame with no escapes", gs, prof)
					}
					if got != want {
						t.Fatalf("%s %v subdued=%v %v: wrapped frame differs (%d vs %d bytes)", gs, prof, sub, keys, len(got), len(want))
					}
				}
			}
		}
	}
}
