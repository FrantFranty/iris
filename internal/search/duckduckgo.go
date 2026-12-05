// duckduckgo.go scrapes the keyless DuckDuckGo endpoints — no API
// key (task.md §4). Primary: lite.duckduckgo.com/lite/?q=… (stable,
// minimal HTML). Fallback: duckduckgo.com/html/?q=… when Lite is
// blocked or its layout changes. Both fall back further to the
// guaranteed GenericParse.
package search

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

type DuckDuckGo struct{ Endpoint string }

func (DuckDuckGo) Name() string { return "duckduckgo" }

func (d DuckDuckGo) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(d.Endpoint, "/")
	if base == "" {
		base = "https://lite.duckduckgo.com"
	}
	q := url.QueryEscape(query)

	// Path 1: Lite endpoint.
	res, err := fetchAndParse(ctx, "duckduckgo", base+"/lite/?q="+q, limit,
		func(b []byte) []SearchResult { return parseDDGLite(b, limit) })
	if err == nil && len(res) > 0 {
		return res, nil
	}

	// Path 2: html.duckduckgo.com endpoint (different backend layout,
	// often still up when Lite is rate-limiting).
	res2, err2 := fetchAndParse(ctx, "duckduckgo", "https://html.duckduckgo.com/html/?q="+q, limit,
		func(b []byte) []SearchResult { return parseDDGHTML(b) })
	if err2 == nil && len(res2) > 0 {
		return res2, nil
	}
	if err != nil && err2 != nil {
		return nil, fmt.Errorf("duckduckgo: lite: %v; html: %v", err, err2)
	}
	return nil, fmt.Errorf("duckduckgo: no results parsed")
}

// parseDDGLite extracts results from the DuckDuckGo Lite HTML. Kept
// separate from Search so it can be regression-tested against saved
// fixture pages (the live layout changes without notice).
func parseDDGLite(body []byte, limit int) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}

	var results []SearchResult
	pos := 0
	// Lite layout: <a class='result-link' href='//duckduckgo.com/l/?uddg=…'>
	// followed by <td class='result-snippet'>.
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "a" && hasClass(n, "result-link")
	}, func(a *html.Node) {
		if pos >= limit {
			return
		}
		href := attr(a, "href")
		if u, err := url.Parse(href); err == nil && (u.Path == "/l/" || u.Path == "/l") {
			if real := u.Query().Get("uddg"); real != "" {
				href = real
			}
		}
		if strings.HasPrefix(href, "//") {
			href = "https:" + href
		}
		if !strings.HasPrefix(href, "http") {
			return
		}
		title := textOf(a)
		if title == "" {
			return
		}
		pos++
		results = append(results, SearchResult{
			Source: "duckduckgo", URL: href, Title: title,
			Position: pos,
		})
	})
	// Snippets live in sibling table cells; attach by order.
	si := 0
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && hasClass(n, "result-snippet")
	}, func(s *html.Node) {
		if si < len(results) {
			results[si].Snippet = textOf(s)
			si++
		}
	})
	return results
}

// parseDDGHTML extracts results from the html.duckduckgo.com layout:
// <div class="result"> wrappers with <a class="result__a"> title
// links (uddg-wrapped) and <a class="result__snippet"> snippets.
func parseDDGHTML(body []byte) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	var results []SearchResult
	pos := 0
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "a" && hasClass(n, "result__a")
	}, func(a *html.Node) {
		if pos >= limitParse(a) {
			return
		}
		href := attr(a, "href")
		if u, err := url.Parse(href); err == nil && (u.Path == "/l/" || u.Path == "/l") {
			if real := u.Query().Get("uddg"); real != "" {
				href = real
			}
		}
		if strings.HasPrefix(href, "//") {
			href = "https:" + href
		}
		if !strings.HasPrefix(href, "http") {
			return
		}
		title := textOf(a)
		if title == "" {
			return
		}
		pos++
		results = append(results, SearchResult{
			Source: "duckduckgo", URL: href, Title: title, Position: pos,
		})
	})
	// Snippets: match by preceding result index — DDG html lists them
	// in the same order as the title links.
	si := 0
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && hasClass(n, "result__snippet")
	}, func(s *html.Node) {
		if si < len(results) {
			results[si].Snippet = textOf(s)
			si++
		}
	})
	return results
}

// limitParse reports the shared per-parse result cap (kept tiny so the
// pos>=limit checks stay one-liners in specific parsers).
func limitParse(*html.Node) int { return 25 }
