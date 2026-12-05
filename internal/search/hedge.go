// hedge.go — hedged per-source deadline. Slow engines (Bing HTML
// warm-up, browser sources stuck on captcha walls) must not define
// the search latency: once a quorum of sources has answered, laggards
// get a short grace window and are then abandoned.
package search

import (
	"context"
	"sync"
	"time"
)

// hedgeTracker watches how many enabled sources have finished and
// derives per-source deadlines: every source runs to its full budget,
// but when quorumFor(total) sources have completed, the remaining
// stragglers are cut off after the grace window.
type hedgeTracker struct {
	mu      sync.Mutex
	cond    *sync.Cond
	total   int
	doneCnt int
}

func newHedge(total int) *hedgeTracker {
	h := &hedgeTracker{total: total}
	h.cond = sync.NewCond(&h.mu)
	return h
}

// done marks one source finished and wakes the waiters.
func (h *hedgeTracker) done() {
	h.mu.Lock()
	h.doneCnt++
	h.cond.Broadcast()
	h.mu.Unlock()
}

// sourceCtx wraps parent with the hedge policy for one source: full
// budget until quorum answers, then a grace window. The cancel func
// must always be called by the owner.
func (h *hedgeTracker) sourceCtx(parent context.Context, full, grace time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, full)
	go func() {
		h.mu.Lock()
		for h.doneCnt < quorumFor(h.total) {
			// Wake up also when the parent dies so the goroutine exits.
			h.mu.Unlock()
			select {
			case <-parent.Done():
				return
			default:
			}
			h.mu.Lock()
			// done() broadcasts after incrementing; re-check.
			if h.doneCnt >= quorumFor(h.total) {
				break
			}
			// Avoid busy-wait: tiny sleep before re-checking parent.
			h.mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			h.mu.Lock()
		}
		h.mu.Unlock()

		select {
		case <-time.After(grace):
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// quorumFor returns how many finished sources trigger the grace
// window: 60% of the field, at least 2 (but never more than total).
func quorumFor(total int) int {
	q := total * 6 / 10
	if q < 2 {
		q = total
		if q > 2 {
			q = 2
		}
	}
	if q > total {
		q = total
	}
	return q
}
