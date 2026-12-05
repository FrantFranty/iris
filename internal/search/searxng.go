// searxng.go queries SearXNG instances' JSON API. Two modes:
//   - self-hosted (SEARXNG_URL) — the reliable way, always tried first;
//   - public instances with format=json enabled (SEARXNG_PUBLIC list) —
//     best-effort extras: a hit on any one of them adds a whole
//     meta-index (Google/Bing/DDG mixes) of fresh results.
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

type SearXNG struct {
	BaseURL string // e.g. http://127.0.0.1:8888
}

func (SearXNG) Name() string { return "searxng" }

// SearXPub probes a comma-separated list of public SearXNG instances
// with JSON enabled; first success wins. Enabled only when the list
// is non-empty (SEARXNG_PUBLIC).
type SearXPub struct{ Instances []string }

func (SearXPub) Name() string { return "searx_public" }

// PublicSearXNGDefaults is a small starter list of instances known to
// (or likely to) serve format=json. Users can extend via SEARXNG_PUBLIC.
var PublicSearXNGDefaults = []string{
	"https://searx.be",
	"https://search.bus-hit.me",
	"https://searx.tiekoetter.com",
	"https://opnxng.com",
	"https://priv.au",
}

type searxResp struct {
	Results []struct {
		URL     string `json:"url"`
		Title   string `json:"title"`
		Content string `json:"content"`
	} `json:"results"`
}

func (s SearXNG) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	if strings.TrimSpace(s.BaseURL) == "" {
		return nil, fmt.Errorf("searxng: not configured")
	}
	return searxJSON(ctx, "searxng", s.BaseURL, query, limit)
}

func (s SearXPub) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	if len(s.Instances) == 0 {
		return nil, fmt.Errorf("searx_public: not configured")
	}
	var lastErr error
	for _, inst := range s.Instances {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		res, err := searxJSON(ctx, "searx_public", inst, query, limit)
		if err == nil && len(res) > 0 {
			return res, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("searx_public: all instances empty/blocked")
	}
	return nil, lastErr
}

func searxJSON(ctx context.Context, source, base, query string, limit int) ([]SearchResult, error) {
	u := strings.TrimRight(base, "/") + "/search?" + url.Values{
		"q":      {query},
		"format": {"json"},
	}.Encode()

	_, body, err := httpx.Get(ctx, u, 6*time.Second, 2<<20)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	var r searxResp
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("%s json: %w", source, err)
	}
	var results []SearchResult
	for i, item := range r.Results {
		if i >= limit {
			break
		}
		results = append(results, SearchResult{
			Source: source, URL: item.URL, Title: item.Title,
			Snippet: item.Content, Position: i + 1,
		})
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("%s: 0 results from %s (json disabled?)", source, base)
	}
	return results, nil
}
