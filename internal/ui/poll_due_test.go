package ui

import (
	"context"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// cadencePoller is a live poller with its own name and cadence.
type cadencePoller struct {
	workflow.Base
	name  string
	every time.Duration
	polls int
}

func (p *cadencePoller) Name() string              { return p.name }
func (p *cadencePoller) PollEvery() time.Duration  { return p.every }
func (*cadencePoller) Live(workflow.App) bool      { return true }
func (*cadencePoller) ApplyPoll(workflow.App, any) {}
func (p *cadencePoller) Poll(context.Context, ghapi.Client) (any, error) {
	p.polls++
	return nil, nil
}

// TestPollEachAtItsOwnCadence: a 30-second poller and a two-minute one:
// the ticks between poll only the first; the second is polled when its
// own cadence comes round, not every 30 seconds.
func TestPollEachAtItsOwnCadence(t *testing.T) {
	h := newHarness(t)
	fast := &cadencePoller{name: "fast", every: 30 * time.Second}
	slow := &cadencePoller{name: "slow", every: 2 * time.Minute}
	set, err := workflow.NewSet(nil, fast, slow)
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	was := fx.Now
	t.Cleanup(func() { fx.Now = was })
	now := 1000.0
	fx.Now = func() float64 { return now }
	h.load()
	if h.m.nextPollAt != now+30 {
		t.Fatalf("armed at %v, want %v", h.m.nextPollAt, now+30)
	}
	for range 3 {
		now = h.m.nextPollAt
		h.m.Update(tickMsg{gen: h.m.tickGen})
		h.pump()
	}
	if fast.polls != 3 || slow.polls != 0 {
		t.Fatalf("after 90s: fast %d, slow %d polls, want 3 and 0", fast.polls, slow.polls)
	}
	now = h.m.nextPollAt
	h.m.Update(tickMsg{gen: h.m.tickGen})
	h.pump()
	if fast.polls != 4 || slow.polls != 1 {
		t.Errorf("after 120s: fast %d, slow %d polls, want 4 and 1", fast.polls, slow.polls)
	}
}
