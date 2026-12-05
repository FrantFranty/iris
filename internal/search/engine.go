// engine.go is the concurrent orchestrator: it runs all enabled sources
// in parallel with a per-source timeout, a hedged global deadline, and
// never fails the whole search because one source failed (§4, §42, §43).
//
// Latency model (perf): the response time of /api/search tracks the
// fast majority of sources, not the slowest one. Disabled sources and
// finished fast sources count toward the hedge quorum; when 60% of the
// field is in, laggards get a short grace window (hedgeGrace) and are
// then abandoned — their statuses report "global timeout".
package search

import (
	"context"
	"sync"
	"time"
)

// hedgeGrace is the extra window a straggler gets after the quorum of
// sources has finished. 3s keeps browser-based engines viable (their
// first navigation takes ~2-3s) without letting them define p95.
const hedgeGrace = 3 * time.Second

// SourceStatus reports the outcome of one source for a query.
type SourceStatus struct {
	Name   string `json:"name"`
	Status Status `json:"status"`
	Count  int    `json:"count"`
	MS     int64  `json:"ms"`
	Error  string `json:"error,omitempty"`
}

// Engine manages the set of sources and runs them concurrently.
type Engine struct {
	sources []Source
	enabled map[string]bool // disabled set (not configured)
	timeout time.Duration
	weights map[string]float64
}

// NewEngine builds an engine; sources whose dependencies are not
// configured are marked disabled rather than skipped silently.
func NewEngine(timeout time.Duration, weights map[string]float64, sources ...Source) *Engine {
	enabled := make(map[string]bool, len(sources))
	for _, s := range sources {
		enabled[s.Name()] = true
	}
	return &Engine{sources: sources, enabled: enabled, timeout: timeout, weights: weights}
}

// Disable marks a source as not configured (it reports "disabled").
func (e *Engine) Disable(name string) { e.enabled[name] = false }

// Sources returns the configured source names and their enabled state.
func (e *Engine) SourceStates() map[string]bool {
	m := make(map[string]bool, len(e.sources))
	for _, s := range e.sources {
		m[s.Name()] = e.enabled[s.Name()]
	}
	return m
}

// Run executes every enabled source concurrently. The returned results
// are merged in source order; statuses describe every source.
func (e *Engine) Run(ctx context.Context, query string, limit int) ([]SearchResult, []SourceStatus) {
	type out struct {
		idx     int
		results []SearchResult
		status  SourceStatus
	}
	enabledCount := 0
	for _, s := range e.sources {
		if e.enabled[s.Name()] {
			enabledCount++
		}
	}
	hedge := newHedge(enabledCount)
	resultsCh := make(chan out, len(e.sources))
	var wg sync.WaitGroup

	for idx, src := range e.sources {
		wg.Add(1)
		go func(idx int, s Source) {
			defer wg.Done()
			st := SourceStatus{Name: s.Name(), Status: StatusOK}
			if !e.enabled[s.Name()] {
				st.Status = StatusDisabled
				resultsCh <- out{idx: idx, results: nil, status: st}
				return
			}
			start := time.Now()
			// Hedged deadline: full budget until the quorum answers,
			// then a short grace window for stragglers.
			sctx, cancel := hedge.sourceCtx(ctx, e.timeout, hedgeGrace)
			defer cancel()

			res, err := s.Search(sctx, query, limit)
			st.MS = time.Since(start).Milliseconds()
			if err != nil {
				if ctx.Err() != nil {
					st.Status = StatusError
					st.Error = "global timeout"
				} else {
					st.Status = StatusError
					st.Error = err.Error()
				}
				resultsCh <- out{idx: idx, results: nil, status: st}
				hedge.done()
				return
			}
			st.Count = len(res)
			if len(res) == 0 {
				st.Status = StatusEmpty
			}
			resultsCh <- out{idx: idx, results: res, status: st}
			hedge.done()
		}(idx, src)
	}

	go func() {
		wg.Wait()
		close(resultsCh)
	}()

	// Collect into fixed slots so statuses and merged results keep the
	// deterministic source registration order instead of goroutine
	// completion order (bug found in review: UI chips shuffled).
	outs := make([]out, len(e.sources))
	for o := range resultsCh {
		outs[o.idx] = o
	}
	// Per-source outcome log lines (always on): status chips in the UI
	// mirror these, but logs are where the "why" lives.
	for _, o := range outs {
		if o.status.Status == StatusError {
			dbgAlways("source %-11s %-8s %4dms count=%d: %s",
				o.status.Name, o.status.Status, o.status.MS, o.status.Count, o.status.Error)
		} else {
			dbgAlways("source %-11s %-8s %4dms count=%d",
				o.status.Name, o.status.Status, o.status.MS, o.status.Count)
		}
	}
	merged := make([]SearchResult, 0, len(e.sources)*limit)
	statuses := make([]SourceStatus, 0, len(e.sources))
	for _, o := range outs {
		statuses = append(statuses, o.status)
		merged = append(merged, o.results...)
	}
	return merged, statuses
}

// Weights exposes configured per-source RRF weights (§12).
func (e *Engine) Weights() map[string]float64 { return e.weights }
