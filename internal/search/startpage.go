// startpage.go — Startpage (Google index). Three routes, first
// available wins: (1) the shared browser — a real Chromium renders
// the SPA and its bot checks pass; (2) plain HTTP for networks where
// no challenge is served; (3) the Anubis proof-of-work handshake,
// after which the React SPA shell arrives and jsonStateResults
// (fallback.go) extracts hydrating data if present.
package search

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-rod/rod"

	"golang.org/x/net/html"

	"github.com/FrantFranty/iris/internal/browser"
)

// Startpage scrapes https://www.startpage.com/sp/search?query=…
type Startpage struct {
	Endpoint string
	Browser  *browser.Manager
}

func (Startpage) Name() string { return "startpage" }

func (s Startpage) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(s.Endpoint, "/")
	if base == "" {
		base = "https://www.startpage.com"
	}
	endpoint := base + "/sp/search?" + url.Values{"query": {query}}.Encode()

	// Path 1: real browser (SPA renders, checks pass).
	if s.Browser != nil && s.Browser.Enabled() {
		var bres []SearchResult
		berr := s.Browser.Use(ctx, endpoint, func(p *rod.Page) error {
			bres = parseStartpageDOM(p, limit)
			return nil
		})
		if berr == nil && len(bres) > 0 {
			dbgf("startpage browser path: %d results", len(bres))
			return bres, nil
		}
		if berr != nil {
			dbgf("startpage browser path failed: %v", berr)
		}
	}

	// Path 2: plain fetch (works when no challenge is served).
	res, err := fetchAndParse(ctx, "startpage", endpoint, limit, parseStartpage)
	dbgf("startpage plain fetch: err=%v results=%d", err, len(res))
	if err == nil && len(res) > 0 {
		return res, nil
	}

	// Path 3: Anubis PoW handshake, then authenticated fetch with the
	// generic-parsing fallback chain (HTML → JSON state). The PoW at
	// difficulty 6 takes a few seconds of hashing, so the timeout covers
	// solve + pass + re-fetch.
	body, aerr := anubisGet(ctx, endpoint, 20*time.Second, 1<<20)
	if aerr != nil {
		if err != nil {
			return nil, fmt.Errorf("startpage: plain: %v; anubis: %v", err, aerr)
		}
		return nil, fmt.Errorf("startpage: anubis: %w", aerr)
	}
	dbgf("startpage authenticated fetch: bytes=%d", len(body))
	if root, perr := html.Parse(strings.NewReader(string(body))); perr == nil && botPage(root) {
		return nil, fmt.Errorf("startpage: bot page after anubis pass")
	}
	if res := parseStartpage(body); len(res) > 0 {
		dbgf("startpage specific parse: %d results", len(res))
		return res, nil
	}
	if res := GenericParse(body, "startpage", limit); len(res) > 0 {
		dbgf("startpage generic parse: %d results", len(res))
		return res, nil
	}
	if res := jsonStateResults(body, "startpage", limit); len(res) > 0 {
		dbgf("startpage json-state parse: %d results", len(res))
		return res, nil
	}
	return nil, fmt.Errorf("startpage: no results after anubis pass (bytes=%d)", len(body))
}

// parseStartpageDOM reads results from the live Startpage SPA.
func parseStartpageDOM(p *rod.Page, limit int) []SearchResult {
	_ = p.WaitDOMStable(3*time.Second, 0.9)
	var out []SearchResult
	pos := 0
	seen := map[string]bool{}

	// Desktop grid: section.w-gl > div.w-gl__result > a.w-gl__result-title.
	links, err := p.Elements("a.w-gl__result-title, div.w-gl__result a[href]")
	if err != nil || len(links) == 0 {
		// Challenge/blank page.
		return nil
	}
	for _, a := range links {
		if pos >= limit {
			break
		}
		href, _ := a.Attribute("href")
		if href == nil || !strings.HasPrefix(*href, "http") {
			continue
		}
		u, err := url.Parse(*href)
		if err != nil || strings.HasSuffix(u.Host, "startpage.com") {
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
			Source: "startpage", URL: *href, Title: title, Position: pos,
		})
	}
	return out
}

// parseStartpage extracts results from Startpage's server-rendered
// SERP: containers with class "w-gl__result" (or legacy "result"),
// title <a> with a https href outside startpage.com.
func parseStartpage(body []byte) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	var results []SearchResult
	pos := 0
	seen := map[string]bool{}
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode &&
			hasClass(n, "w-gl__result") || n.Type == html.ElementNode && hasClass(n, "result") && n.Data == "div"
	}, func(n *html.Node) {
		if pos >= 25 {
			return
		}
		var link, title string
		forEachElement(n, func(c *html.Node) bool {
			return c.Type == html.ElementNode && c.Data == "a"
		}, func(a *html.Node) {
			if title != "" {
				return
			}
			href := attr(a, "href")
			if !strings.HasPrefix(href, "http") {
				return
			}
			u, err := url.Parse(href)
			if err != nil || strings.HasSuffix(u.Host, "startpage.com") {
				return
			}
			txt := textOf(a)
			if len(txt) < 3 {
				return
			}
			link, title = href, txt
		})
		if link == "" || title == "" || seen[link] {
			return
		}
		seen[link] = true
		pos++
		sr := SearchResult{Source: "startpage", URL: link, Title: title, Position: pos}
		forEachElement(n, func(c *html.Node) bool {
			return c.Type == html.ElementNode && (hasClass(c, "w-gl__description") || hasClass(c, "description"))
		}, func(d *html.Node) {
			if sr.Snippet == "" {
				sr.Snippet = textOf(d)
			}
		})
		results = append(results, sr)
	})
	return results
}
