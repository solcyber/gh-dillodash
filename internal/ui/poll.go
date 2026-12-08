package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// The poll is the light sibling of the refresh: while a workflow has
// something in flight (workflow.Poller), its Poll runs on a goroutine of
// its own every PollEvery with a few small calls, and the patch lands
// in ApplyPoll on the UI goroutine. Nothing else moves: the list keeps
// its rows, the detail its item; only what the poller owns changes.

// pollResult is what the poll goroutine sends back.
type pollResult struct {
	patches map[string]any
	err     string
	retryAt time.Time // set when err is a rate limit
	limited bool
	seq     int // m.refreshSeq when the poll started
}

type pollDoneMsg struct{ out *pollResult }

// pollClock is the frame clock as a time, for the workflows' poll
// bookkeeping (each poller's last read).
func pollClock() time.Time { return time.Unix(0, int64(fx.Now()*float64(time.Second))) }

// schedulePoll arms the next poll for the first poller due, each at its
// own cadence, or disarms it when nothing is in flight.
func (m *Model) schedulePoll() {
	d, ok := m.wf.NextPoll(m, pollClock(), m.pollEvery)
	if !ok {
		m.nextPollAt = 0
		return
	}
	m.nextPollAt = fx.Now() + d.Seconds()
}

// pollSooner re-arms the poll when a poller is now due sooner than it
// is armed (an action quickened one).
func (m *Model) pollSooner() {
	if m.polling {
		return
	}
	d, ok := m.wf.NextPoll(m, pollClock(), m.pollEvery)
	if !ok {
		return
	}
	if at := fx.Now() + d.Seconds(); m.nextPollAt == 0 || at < m.nextPollAt {
		m.nextPollAt = at
	}
}

func (m *Model) pollDue() bool { return m.nextPollAt > 0 && fx.Now() >= m.nextPollAt }

// poll starts one poll cycle: the live pollers that are due, side by
// side. A refresh in flight re-derives everything a poll watches and
// re-arms the poll when it lands, so the cycle is skipped under one; a
// rate-limit wall pushes it past the wall.
func (m *Model) poll() {
	if m.polling || m.refreshing {
		return
	}
	if hold := m.backoff.RateLimitWait(clock.Now()); hold > 0 {
		m.nextPollAt = fx.Now() + hold.Seconds() + 1
		return
	}
	due := m.wf.DuePollers(m, pollClock(), m.pollEvery)
	if len(due) == 0 {
		m.schedulePoll() // nothing due (one went idle): the next one, or none
		return
	}
	m.polling = true
	m.nextPollAt = 0 // re-armed by applyPoll
	gh, wf, ctx := m.gh, m.wf, ghapi.WithSource(m.ctx, "poll")
	seq := m.refreshSeq
	go func() {
		out := &pollResult{seq: seq}
		defer func() {
			if r := recover(); r != nil {
				out.err = fmt.Sprintf("poll failed: %v", r)
			}
			m.send(pollDoneMsg{out})
		}()
		patches, err := wf.PollAll(ctx, gh, due)
		out.patches = patches
		if err != nil {
			out.err = err.Error()
			if e, ok := ghapi.AsError(err); ok && e.IsRateLimit() {
				out.limited, out.retryAt = true, e.RetryAt
			}
		}
	}()
}

// applyPoll lands a poll's patches and arms the next cycle. Patches
// read before a refresh that has since landed are dropped: the refresh
// is newer. A rate limit raises the same wall the refresh honors; any
// other failure (a poller that panicked) keeps the last known progress
// and retries at twice the cadence without touching the refresh's
// backoff. Either is said on the warn line, ahead of the refresh's own
// warnings, until the next refresh replaces them.
func (m *Model) applyPoll(out *pollResult) {
	m.polling = false
	if len(out.patches) > 0 && out.seq == m.refreshSeq {
		m.wf.ApplyPolls(m, out.patches)
	}
	switch {
	case out.limited:
		m.backoff.RateLimit(out.retryAt)
		m.holdSeq = m.msgSeq
		wait := m.backoff.RateLimitWait(clock.Now())
		m.pollWarn("rate limited — live progress paused until " + clock.Now().Add(wait).Local().Format("15:04:05"))
		m.nextPollAt = fx.Now() + wait.Seconds() + 1
	case out.err != "":
		m.pollWarn("live progress: " + out.err)
		if d := m.wf.PollEvery(m); d > 0 {
			m.nextPollAt = fx.Now() + 2*d.Seconds()
		} else {
			m.nextPollAt = 0
		}
	default:
		m.schedulePoll()
	}
}

// pollWarn puts a poll's trouble at the head of the warn line, once.
func (m *Model) pollWarn(note string) {
	switch {
	case m.warn == "":
		m.warn = note
	case !strings.HasPrefix(m.warn, note):
		m.warn = note + "; " + m.warn
	}
}

// liveDetail reports whether the open detail's row changes between
// refreshes: its card is then rebuilt every frame (drawDetail).
func (m *Model) liveDetail() bool {
	if m.detail == nil {
		return false
	}
	if m.detailPartial {
		return true // its reading line's spinner turns until the read lands
	}
	var want model.Ident
	switch d := m.detail.(type) {
	case *model.PR:
		want = d.Ident()
	case *model.Issue:
		want = d.Ident()
	default:
		return false
	}
	for _, r := range m.rows {
		if r.Ident() == want {
			return m.wf.LiveRow(m, r)
		}
	}
	return false
}
