// brave.go scrapes Brave Search HTML results (search.brave.com/search?q=)
// — keyless, per task.md §4. The paid Brave API is intentionally NOT used.
package search

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

type Brave struct{ Endpoint string }

func (Brave) Name() string { return "brave" }

func (b Brave) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(b.Endpoint, "/")
	if base == "" {
		base = "https://search.brave.com"
	}
	endpoint := base + "/search?q=" + url.QueryEscape(query)
	res, err := fetchAndParse(ctx, "brave", endpoint, limit, parseBrave)
	if err != nil {
		return nil, fmt.Errorf("brave: %w", err)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("brave: no results parsed (layout changed or blocked)")
	}
	return res, nil
}

// parseBrave extracts results from Brave's HTML: result containers
// with class "snippet" whose first external <a href> is the title
// link; description in .snippet-description. Dedup by URL (nested
// containers repeat).
func parseBrave(body []byte) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	var results []SearchResult
	pos := 0
	seen := map[string]bool{}
	// Brave layout: result containers with class "snippet" whose first
	// external <a href> is the title link; description in
	// .snippet-description. Deduplicate by URL (nested containers repeat).
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && hasClass(n, "snippet") && !hasClass(n, "snippet-description")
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
			if err != nil {
				return
			}
			if strings.HasSuffix(u.Host, "brave.com") {
				return
			}
			txt := textOf(a)
			if len(txt) < 3 {
				return
			}
			link = href
			title = txt
		})
		if link == "" || title == "" || seen[link] {
			return
		}
		seen[link] = true
		pos++
		sr := SearchResult{
			Source: "brave", URL: link, Title: title, Position: pos,
		}
		// Snippet: nearest .snippet-description inside this container.
		forEachElement(n, func(c *html.Node) bool {
			return c.Type == html.ElementNode && (hasClass(c, "snippet-description") || hasClass(c, "generic-snippet"))
		}, func(s *html.Node) {
			if sr.Snippet == "" {
				sr.Snippet = textOf(s)
			}
		})
		results = append(results, sr)
	})
	return results
}
