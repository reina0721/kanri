package tickets

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fixedClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fixedClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestTicketSingleUseAtomicRedemptionAndExpiry(t *testing.T) {
	clk := &fixedClock{now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	st, err := NewStore(Options{Clock: clk, TTL: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}

	grant, err := st.Issue(t.Context(), "acc-1", 42, []string{"user:acc-1", "video:v1"})
	if err != nil || grant.Ticket == "" {
		t.Fatalf("issue failed: grant=%+v err=%v", grant, err)
	}

	// Concurrent redemption: strictly 1 of 16 goroutines may succeed.
	var wins atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if id, ok := st.Redeem(t.Context(), grant.Ticket); ok {
				if id.AccountID != "acc-1" || id.UID != 42 {
					t.Errorf("unexpected identity: %+v", id)
				}
				wins.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 atomic ticket redemption, got %d", wins.Load())
	}

	// Expired ticket must fail redemption.
	grant2, err := st.Issue(t.Context(), "acc-2", 99, []string{"user:acc-2"})
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(31 * time.Second)
	if _, ok := st.Redeem(t.Context(), grant2.Ticket); ok {
		t.Fatal("expected expired ticket redemption to fail")
	}
}
