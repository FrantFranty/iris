// marginalia.go — free keyless Marginalia source via api2
// .marginalia-search.com. The documented "public" API key works without
// registration (shared rate limit; on 503 the engine just reports an
// error status for that query). Independent, non-commercial index —
// adds exactly the Kagi-style diversity of sources.
package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/FrantFranty/iris/internal/httpx"
)

// Marginalia queries the official JSON API with the free "public" key.
type Marginalia struct {
	Endpoint string // default https://api2.marginalia-search.com
	APIKey   string // default "public"
}

func (Marginalia) Name() string { return "marginalia" }

type marginaliaResp struct {
	Results []struct {
		URL         string `json:"url"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Quality     float64 `json:"quality"`
	} `json:"results"`
}

func (m Marginalia) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := m.Endpoint
	if base == "" {
		base = "https://api2.marginalia-search.com"
	}
	key := m.APIKey
	if key == "" {
		key = "public"
	}
	endpoint := base + "/search?" + url.Values{
		"query": {query},
		"count": {fmtInt(min(limit, 100))},
	}.Encode()

	_, body, err := httpx.GetWithHeaders(ctx, endpoint, map[string]string{
		"API-Key": key,
	}, 6*time.Second, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("marginalia: %w", err)
	}
	return parseMarginalia(body, limit), nil
}

// parseMarginalia parses the API JSON response (pure function).
func parseMarginalia(body []byte, limit int) []SearchResult {
	var r marginaliaResp
	if err := json.Unmarshal(body, &r); err != nil {
		return nil
	}
	results := make([]SearchResult, 0, len(r.Results))
	for i, item := range r.Results {
		if i >= limit {
			break
		}
		if item.URL == "" {
			continue
		}
		results = append(results, SearchResult{
			Source: "marginalia", URL: item.URL, Title: item.Title,
			Snippet: item.Description, Position: i + 1,
		})
	}
	return results
}
