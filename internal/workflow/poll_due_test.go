package workflow

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
)

// waitPoller polls by calling wait first (a test holds it there).
type waitPoller struct {
	pollStub
	wait func()
	mu   sync.Mutex
}

func (p *waitPoller) Poll(ctx context.Context, gh ghapi.Client) (any, error) {
	if p.wait != nil {
		p.wait()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pollStub.Poll(ctx, gh)
}

func same(d time.Duration) time.Duration { return d }

// TestDuePollersAtTheirOwnCadence: each live poller is due its own
// cadence after its last read (a refresh reads them all); one not live
// is never due; NextPoll is the first one due.
func TestDuePollersAtTheirOwnCadence(t *testing.T) {
	fast := &pollStub{stub: stub{name: "fast", order: 10}, live: true, every: 30 * time.Second}
	slow := &pollStub{stub: stub{name: "slow", order: 20}, live: true, every: 2 * time.Minute}
	idle := &pollStub{stub: stub{name: "idle", order: 30}, live: false, every: 10 * time.Second}
	s, err := NewSet(nil, fast, slow, idle)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s.Polled(t0)
	if d, ok := s.NextPoll(nil, t0, same); !ok || d != 30*time.Second {
		t.Fatalf("next %v %v, want 30s", d, ok)
	}
	if due := s.DuePollers(nil, t0.Add(10*time.Second), same); len(due) != 0 {
		t.Errorf("due at 10s: %v", due)
	}
	if due := s.DuePollers(nil, t0.Add(30*time.Second), same); !reflect.DeepEqual(due, []string{"fast"}) {
		t.Errorf("due at 30s: %v, want [fast]", due)
	}
	if d, _ := s.NextPoll(nil, t0.Add(30*time.Second), same); d != 30*time.Second {
		t.Errorf("next after the fast poll: %v", d)
	}
	if due := s.DuePollers(nil, t0.Add(2*time.Minute), same); !reflect.DeepEqual(due, []string{"fast", "slow"}) {
		t.Errorf("due at 2m: %v, want both", due)
	}
	// the dashboard's stretch (idle, budget) applies to each cadence
	if d, _ := s.NextPoll(nil, t0.Add(2*time.Minute), func(d time.Duration) time.Duration { return 2 * d }); d != time.Minute {
		t.Errorf("stretched next: %v, want 1m", d)
	}
	fast.live, slow.live = false, false
	if _, ok := s.NextPoll(nil, t0, same); ok {
		t.Error("nothing live, yet a poll is due")
	}
	if due := s.DuePollers(nil, t0.Add(time.Hour), same); len(due) != 0 {
		t.Errorf("nothing live: %v", due)
	}
}

// TestPollAllSideBySide: the pollers poll at once (the first one waits
// for the second to have polled), a rate limit from one keeps the
// other's patch, and a panic is a failure said as one.
func TestPollAllSideBySide(t *testing.T) {
	b := &waitPoller{pollStub: pollStub{stub: stub{name: "b", order: 20}, live: true, patch: "pb"}}
	polled := make(chan struct{})
	b.wait = func() { close(polled) }
	a := &waitPoller{pollStub: pollStub{stub: stub{name: "a", order: 10}, live: true, patch: "pa",
		err: &ghapi.Error{Status: 429, Message: "rate limited", RetryAt: time.Now().Add(time.Minute)}}}
	a.wait = func() {
		select {
		case <-polled:
		case <-time.After(3 * time.Second):
			t.Error("a's poll waited for b's in vain: they ran one after the other")
		}
	}
	s, err := NewSet(nil, a, b)
	if err != nil {
		t.Fatal(err)
	}
	patches, err := s.PollAll(context.Background(), nil, []string{"a", "b"})
	if !ghapi.IsRateLimit(err) || patches["a"] != "pa" || patches["b"] != "pb" {
		t.Errorf("patches %v err %v", patches, err)
	}
	panicky := &panicPoller{pollStub{stub: stub{name: "p", order: 30}, live: true}}
	s, _ = NewSet(nil, panicky, &pollStub{stub: stub{name: "q", order: 40}, live: true, patch: "pq"})
	patches, err = s.PollAll(context.Background(), nil, []string{"p", "q"})
	if err == nil || !strings.Contains(err.Error(), "poll failed: nil map") || patches["q"] != "pq" {
		t.Errorf("a panic: patches %v err %v", patches, err)
	}
}

type panicPoller struct{ pollStub }

func (*panicPoller) Poll(context.Context, ghapi.Client) (any, error) { panic("nil map") }
