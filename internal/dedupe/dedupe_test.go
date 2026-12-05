package dedupe

import (
	"testing"

	"github.com/FrantFranty/iris/internal/search"
)

func TestURLDedupe(t *testing.T) {
	in := []search.SearchResult{
		{Source: "duckduckgo", URL: "https://example.com/page", Title: "A", Position: 1},
		{Source: "brave", URL: "https://example.com/page/", Title: "A", Position: 2},
		{Source: "mojeek", URL: "https://example.com/page?utm_source=x", Title: "A", Position: 3},
	}
	out := Merge(in)
	if len(out) != 1 {
		t.Fatalf("want 1 merged result, got %d", len(out))
	}
	if out[0].SourceCount != 3 {
		t.Errorf("SourceCount = %d, want 3", out[0].SourceCount)
	}
	if len(out[0].Sources) != 3 {
		t.Errorf("Sources = %v, want 3 entries", out[0].Sources)
	}
}

func TestNearDuplicateOnSameDomain(t *testing.T) {
	in := []search.SearchResult{
		{Source: "duckduckgo", URL: "https://example.com/article/1", Title: "How TCP Works", Position: 1},
		{Source: "brave", URL: "https://example.com/article/2", Title: "How TCP Works", Position: 2},
	}
	out := Merge(in)
	if len(out) != 1 {
		t.Fatalf("near-duplicate not merged: got %d results", len(out))
	}
}

func TestDifferentPagesKept(t *testing.T) {
	in := []search.SearchResult{
		{Source: "duckduckgo", URL: "https://a.com/x", Title: "Alpha", Position: 1},
		{Source: "brave", URL: "https://b.com/y", Title: "Beta", Position: 1},
	}
	out := Merge(in)
	if len(out) != 2 {
		t.Fatalf("distinct results merged incorrectly: got %d", len(out))
	}
}
