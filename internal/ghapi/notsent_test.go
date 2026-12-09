package ghapi

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// TestAWriteThatNeverLeftIsNotAmbiguous: a post whose context ends while
// it waits for a request slot, or whose body doesn't encode, never
// reached GitHub, so it is a clean "not done", not "may have posted".
func TestAWriteThatNeverLeftIsNotAmbiguous(t *testing.T) {
	s := newServer(t)
	s.jsonOK("POST", "/repos/acme/infra/issues/7/comments", `{"id": 1}`)
	c := s.client(t)
	if c.slots == nil {
		t.Skip("this client has no request slots")
	}
	for i := 0; i < cap(c.slots); i++ {
		c.slots <- struct{}{} // every slot taken
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _, err := c.doH(ctx, http.MethodPost, s.URL+"/repos/acme/infra/issues/7/comments", map[string]string{"body": "hello"}, "application/json", nil)
	if err == nil || Ambiguous(err) {
		t.Errorf("a post that waited out its context for a slot: err %v, ambiguous %v", err, Ambiguous(err))
	}
	for i := 0; i < cap(c.slots); i++ {
		<-c.slots
	}
	_, _, err = c.doH(context.Background(), http.MethodPost, s.URL+"/repos/acme/infra/issues/7/comments", map[string]any{"body": make(chan int)}, "application/json", nil)
	if err == nil || Ambiguous(err) {
		t.Errorf("a post whose body doesn't encode: err %v, ambiguous %v", err, Ambiguous(err))
	}
	s.mu.Lock()
	n := len(s.requests)
	s.mu.Unlock()
	if n != 0 {
		t.Errorf("neither request should reach the server: %d did", n)
	}
	// a context ended before the call: never sent, whether or not a slot
	// is free (acquire would pick at random)
	done, stop := context.WithCancel(context.Background())
	stop()
	for i := 0; i < 50; i++ {
		if _, _, err := c.doH(done, http.MethodPost, s.URL+"/repos/acme/infra/issues/7/comments", map[string]string{"body": "hello"}, "application/json", nil); err == nil || Ambiguous(err) {
			t.Fatalf("a post on an ended context: err %v, ambiguous %v", err, Ambiguous(err))
		}
	}
	s.mu.Lock()
	n = len(s.requests)
	s.mu.Unlock()
	if n != 0 {
		t.Errorf("a post on an ended context reached the server %d times", n)
	}
	// a request that went out and got no answer stays ambiguous
	if !Ambiguous(&Error{Message: "network error: timeout"}) {
		t.Error("a sent request with no answer is still ambiguous")
	}
}
