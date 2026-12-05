// Package search defines the common search-source contract and result
// model (task.md §6, §7), plus the concurrent orchestrator.
package search

import (
	"context"
	"time"
)

// SearchResult is the normalized form of a result from any source.
// Scoring fields are filled by the ranking package; SourceCount and
// Sources record cross-engine agreement after deduplication.
type SearchResult struct {
	ID          string     `json:"id"`
	Source      string     `json:"-"`
	URL         string     `json:"url"`
	Title       string     `json:"title"`
	Snippet     string     `json:"snippet,omitempty"`
	Domain      string     `json:"domain"`
	Position    int        `json:"-"` // position within its source (1-based)
	PublishedAt *time.Time `json:"-"`

	// Internal scores (not sent to frontend unless debug enabled).
	RRFScore       float64 `json:"-"`
	QualityScore   float64 `json:"-"`
	FreshnessScore float64 `json:"-"`
	AgreementScore float64 `json:"-"`
	FinalScore     float64 `json:"-"`

	SourceCount int      `json:"-"`
	Sources     []string `json:"sources,omitempty"`

	// Content is extracted page text, used for the LLM stage only.
	Content      string `json:"-"`
	ContentChars int    `json:"-"`
}

// Status describes per-source outcome for the UI and logs.
type Status string

const (
	StatusOK       Status = "ok"
	StatusError    Status = "error"
	StatusDisabled Status = "disabled"
	StatusEmpty    Status = "empty"
)

// Source is the interface every search engine implements.
type Source interface {
	Name() string
	Search(ctx context.Context, query string, limit int) ([]SearchResult, error)
}
