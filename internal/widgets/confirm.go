package widgets

import (
	"strings"

	"github.com/solcyber/gh-dillodash/internal/canvas"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/theme"
)

// Confirm is a y/N question on the bottom rows. Only a y or Y answers
// yes; any other key (n, Enter, Esc, anything) answers no. With motion,
// an /approve line in the question breathes between blues.
type Confirm struct {
	Question string
	// Whole: y answers for every line, so the question is withdrawn
	// (Withdraw) rather than drawn clipped when the screen shrinks.
	Whole     bool
	done      bool
	yes       bool
	withdrawn bool
}

// NewConfirm makes a confirm for question (" [y/N]" is appended as drawn).
func NewConfirm(question string) *Confirm { return &Confirm{Question: question} }

// Result is the answer: true only for y/Y.
func (c *Confirm) Result() bool { return c.yes }

// Done says a key answered the question.
func (c *Confirm) Done() bool { return c.done }

// Withdraw ends the question unanswered: no, and Withdrawn says why.
func (c *Confirm) Withdraw() { c.done, c.yes, c.withdrawn = true, false, true }

// Withdrawn says the question ended by Withdraw, not by a key.
func (c *Confirm) Withdrawn() bool { return c.withdrawn }

// Handle answers the question with any key.
func (c *Confirm) Handle(k Key) bool {
	if c.done {
		return true
	}
	c.done = true
	c.yes = k.Name == "" && (k.Rune == 'y' || k.Rune == 'Y')
	return true
}

// Animated says an /approve line breathes (motion on, a color theme).
func (c *Confirm) Animated() bool {
	if fx.Motion != "full" || theme.Current() == theme.Mono {
		return false
	}
	for _, para := range strings.Split(c.Question, "\n") {
		if ApproveCmdRe.MatchString(strings.TrimSpace(para)) {
			return true
		}
	}
	return false
}

// Top is the first row the confirm covers on an h x w screen, its rule
// included: a list behind it keeps the selected row above it.
func (c *Confirm) Top(h, w int) int {
	top := BlockTop(w, c.Question+" [y/N]", h-1)
	if top > 1 {
		top--
	}
	return top
}

// Draw paints the question with its [y/N] as a panel on the bottom
// rows, a gold rule across its top so it reads apart from the screen it
// asks about.
func (c *Confirm) Draw(cv *canvas.Canvas, f *fx.Fx) {
	cmd := "approve.cmd"
	if c.Animated() {
		cmd = []string{"approve.cmd", "approve.cmd.hi", "approve.cmd.hi2", "approve.cmd.hi"}[int(fx.Wave(1.6, 0)*4)%4]
	}
	top := DrawBlock(cv, c.Question+" [y/N]", cv.H-1, "prompt", cmd)
	if top > 1 {
		cv.Fill(top-1, 0, cv.W, "text", false, false)
		cv.PutSegs(top-1, 0, []text.Seg{text.S(strings.Repeat(glyphs.G("rule"), cv.W), "hazard.dim")}, 0, false, false)
	}
}
