package ui

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestSettleKeepsReadsAfterTheReread: an action re-reads its detail after
// its last write (reread), then starts a refresh that reads the same
// detail again. Both see every write. Whichever lands, before or after the
// action's end, is kept: settle used to keep only the re-read itself, so
// a refresh that landed first left the cache empty.
func TestSettleKeepsReadsAfterTheReread(t *testing.T) {
	id := model.Ident{Repo: infra, Number: 101}
	const r = 100.0
	reread, refresh := &model.PR{Number: 101, Title: "re-read"}, &model.PR{Number: 101, Title: "refresh"}

	// both land before the action ends: the newer, the refresh's, is kept
	c := &detailCache{epoch: r - 1, reread: r}
	c.put(id, reread, r)
	c.put(id, refresh, r+1)
	c.settle()
	if e, ok := c.get(id); !ok || e.detail != refresh {
		t.Fatalf("both before settle: kept %v %v, want the refresh's read", e, ok)
	}

	// the refresh lands first, the re-read after: the newer one stays
	c = &detailCache{epoch: r - 1, reread: r}
	c.put(id, refresh, r+1)
	c.put(id, reread, r)
	c.settle()
	if e, ok := c.get(id); !ok || e.detail != refresh {
		t.Fatalf("refresh first: kept %v %v", e, ok)
	}

	// the refresh lands after the action ended (epoch moved past its
	// start): it started after the re-read, so it is kept
	c = &detailCache{epoch: r - 1, reread: r}
	c.put(id, reread, r)
	c.settle()
	c.epoch = r + 5
	c.put(id, refresh, r+1)
	if e, ok := c.get(id); !ok || e.detail != refresh {
		t.Fatalf("refresh after settle: kept %v %v", e, ok)
	}

	// a read that set off before the re-read (before the write) is not
	c = &detailCache{epoch: r - 1, reread: r}
	c.put(id, reread, r)
	c.settle()
	c.epoch = r + 5
	stale := &model.PR{Number: 101, Title: "stale"}
	c.put(id, stale, r-0.5)
	if e, _ := c.get(id); e == nil || e.detail == stale {
		t.Fatalf("a read from before the write replaced the re-read: %v", e)
	}
}
