package search

import (
	"context"
	"testing"
	"time"
)

func TestQuorumFor(t *testing.T) {
	cases := map[int]int{0: 0, 1: 1, 2: 2, 3: 2, 4: 2, 5: 3, 8: 4, 10: 6, 11: 6}
	for total, want := range cases {
		if got := quorumFor(total); got != want {
			t.Errorf("quorumFor(%d)=%d want %d", total, got, want)
		}
	}
}

func TestHedgeCutsOffStragglers(t *testing.T) {
	h := newHedge(3)
	// Source 1 finishes instantly.
	h.done()

	ctx, cancel := h.sourceCtx(context.Background(), 10*time.Second, 120*time.Millisecond)
	defer cancel()

	// Two more finish → quorum(3)=2 reached → straggler ctx dies after grace.
	h.done()
	h.done()

	start := time.Now()
	<-ctx.Done()
	el := time.Since(start)
	if el > 2*time.Second {
		t.Fatalf("straggler not cut off in grace window: %v", el)
	}
}

func TestHedgeFullBudgetBeforeQuorum(t *testing.T) {
	h := newHedge(5)
	ctx, cancel := h.sourceCtx(context.Background(), 150*time.Millisecond, 5*time.Second)
	defer cancel()

	start := time.Now()
	<-ctx.Done()
	if time.Since(start) < 140*time.Millisecond {
		t.Fatalf("ctx died before full budget with no quorum: %v", time.Since(start))
	}
}
