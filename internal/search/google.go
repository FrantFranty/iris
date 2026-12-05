// google.go — Google SERP through the managed browser. Google serves
// results only after its JS checks pass, so plain HTTP gets an empty
// shell; a real Chromium (system or downloaded by rod) renders the
// organic results, which we then read straight from the DOM.
package search

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-rod/rod"

	"github.com/FrantFranty/iris/internal/browser"
)

// Google searches google.com via the shared browser instance.
type Google struct{ Browser *browser.Manager }

func (Google) Name() string { return "google" }

func (g Google) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	if g.Browser == nil {
		return nil, fmt.Errorf("google: browser not configured")
	}
	ep := "https://www.google.com/search?" + url.Values{
		"q":   {query},
		"num": {fmtInt(min(limit, 20))},
		"hl":  {"en"},
	}.Encode()

	var results []SearchResult
	err := g.Browser.Use(ctx, ep, func(p *rod.Page) error {
		results = parseGoogleDOM(p, limit)
		if len(results) == 0 {
			// "unusual traffic" page in the visible window — wait for a
			// one-time manual solve, then re-read.
			if ok, werr := waitCaptchaSolved(p, 45*time.Second); werr == nil && ok {
				results = parseGoogleDOM(p, limit)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("google: %w", err)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("google: no results parsed (captcha?)")
	}
	return results, nil
}

// parseGoogleDOM reads organic results from the live page: div#search
// blocks carry <a href> with either h3 text (desktop) or heading text.
func parseGoogleDOM(p *rod.Page, limit int) []SearchResult {
	var out []SearchResult
	pos := 0
	seen := map[string]bool{}

	blocks, err := p.Elements("div#search a[href]:has(h3), div#rso a[href]:has(h3)")
	if err != nil || len(blocks) == 0 {
		// Fallback: any anchor with an h3 inside the main column.
		blocks, _ = p.Elements("a[href] h3")
		if len(blocks) == 0 {
			return nil
		}
		// Reinterpret: we matched h3 nodes; rod requires elements, so
		// take their parent anchors instead.
		parents := make([]*rod.Element, 0, len(blocks))
		for _, h := range blocks {
			if pa, perr := h.Parent(); perr == nil && pa != nil {
				parents = append(parents, pa)
			}
		}
		blocks = parents
	}

	for _, a := range blocks {
		if pos >= limit {
			break
		}
		href, _ := a.Attribute("href")
		if href == nil || !strings.HasPrefix(*href, "http") {
			continue
		}
		if strings.Contains(*href, "google.com") || strings.Contains(*href, "googleusercontent") {
			continue
		}
		title, _ := a.Text()
		title = strings.TrimSpace(title)
		if len(title) < 3 || seen[*href] {
			continue
		}
		seen[*href] = true
		pos++
		out = append(out, SearchResult{
			Source: "google", URL: *href, Title: title, Position: pos,
		})
	}
	return out
}
