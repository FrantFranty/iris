// wikipedia.go queries the keyless public Wikipedia search API
// (action=query&list=search) — per task.md §4, zero-config source.
// Both English and Russian Wikipedias are queried (independent
// API-backed sources, no scraping involved).
package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/FrantFranty/iris/internal/httpx"
)

type Wikipedia struct{ Endpoint string }

func (Wikipedia) Name() string { return "wikipedia" }

// WikipediaRU is the Russian-language edition — independent source,
// valuable for RF-region queries where en-wiki coverage is thin.
type WikipediaRU struct{ Endpoint string }

func (WikipediaRU) Name() string { return "wikipedia_ru" }

type wikiResp struct {
	Query struct {
		Search []struct {
			Title   string `json:"title"`
			Snippet string `json:"snippet"` // contains <span class="searchmatch"> markup
			Words   int    `json:"wordcount"`
		} `json:"search"`
	} `json:"query"`
}

func (w Wikipedia) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	return wikiSearch(ctx, "wikipedia", w.endpoint("https://en.wikipedia.org"), "en", query, limit)
}

func (w WikipediaRU) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	return wikiSearch(ctx, "wikipedia_ru", w.endpoint("https://ru.wikipedia.org"), "ru", query, limit)
}

func (w Wikipedia) endpoint(def string) string {
	if e := strings.TrimRight(w.Endpoint, "/"); e != "" {
		return e
	}
	return def
}

func (w WikipediaRU) endpoint(def string) string {
	if e := strings.TrimRight(w.Endpoint, "/"); e != "" {
		return e
	}
	return def
}

func wikiSearch(ctx context.Context, source, base, lang, query string, limit int) ([]SearchResult, error) {
	u := base + "/w/api.php?" + url.Values{
		"action":        {"query"},
		"list":          {"search"},
		"srsearch":      {query},
		"srlimit":       {fmtInt(limit)},
		"srprop":        {"snippet"},
		"format":        {"json"},
		"formatversion": {"2"},
	}.Encode()

	_, body, err := httpx.Get(ctx, u, 6*time.Second, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	var r wikiResp
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("%s json: %w", source, err)
	}
	var results []SearchResult
	for i, item := range r.Query.Search {
		if i >= limit {
			break
		}
		title := item.Title
		results = append(results, SearchResult{
			Source:   source,
			URL:      base + "/wiki/" + strings.ReplaceAll(title, " ", "_"),
			Title:    title,
			Snippet:  stripTags(item.Snippet),
			Position: i + 1,
		})
	}
	// Empty Wikipedia response is legitimate (no matching article):
	// not an error, just no contribution.
	return results, nil
}

func fmtInt(n int) string { return fmt.Sprintf("%d", n) }

func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}
