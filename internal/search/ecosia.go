// ecosia.go — best-effort keyless Ecosia scraper (Bing index behind
// the scenes, Kagi-style source diversity). Ecosia may serve a JS-only
// page to non-browser clients; in that case GenericParse finds nothing
// and the source reports an error status without failing the search.
package search

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// Ecosia scrapes https://www.ecosia.org/search?q=…
type Ecosia struct{ Endpoint string }

func (Ecosia) Name() string { return "ecosia" }

func (e Ecosia) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(e.Endpoint, "/")
	if base == "" {
		base = "https://www.ecosia.org"
	}
	endpoint := base + "/search?" + url.Values{"q": {query}}.Encode()

	res, err := fetchAndParse(ctx, "ecosia", endpoint, limit, parseEcosia)
	if err != nil {
		return nil, fmt.Errorf("ecosia: %w", err)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("ecosia: no results parsed (js-only page?)")
	}
	return res, nil
}

// parseEcosia extracts results from Ecosia's server-rendered SERP:
// <a class="result__link"> / <div class="mainline__result"> wrappers
// with title anchors to external hosts.
func parseEcosia(body []byte) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	var results []SearchResult
	pos := 0
	seen := map[string]bool{}
	forEachElement(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "a" {
			return false
		}
		// Title links carry these classes in the current layout.
		return hasClass(n, "result__link") || hasClass(n, "mainline__result-link") ||
			hasClass(n, "result-title") || hasClass(n, "web-result__link")
	}, func(a *html.Node) {
		if pos >= 25 {
			return
		}
		href := attr(a, "href")
		if !strings.HasPrefix(href, "http") {
			return
		}
		u, err := url.Parse(href)
		if err != nil || strings.HasSuffix(u.Host, "ecosia.org") {
			return
		}
		title := textOf(a)
		if len(title) < 3 || seen[href] {
			return
		}
		seen[href] = true
		pos++
		results = append(results, SearchResult{
			Source: "ecosia", URL: href, Title: title, Position: pos,
		})
	})
	return results
}
