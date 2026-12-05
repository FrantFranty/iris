// bing.go — keyless Bing source via direct requests (no API). Two
// short paths:
//
//  1. RSS:  https://www.bing.com/search?q=…&format=rss — a tiny XML
//     feed, far more stable than HTML and trivial to parse.
//  2. HTML: the regular SERP, parsed by a specific parser with the
//     guaranteed GenericParse fallback.
//
// A third guaranteed path (d.hatena style HTML parse via GenericParse)
// is covered by fetchAndParse's fallback chain.
package search

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/FrantFranty/iris/internal/httpx"
)

// Bing hits bing.com directly; Endpoint defaults to https://www.bing.com.
type Bing struct{ Endpoint string }

func (Bing) Name() string { return "bing" }

// rssItem mirrors one <item> of Bing's RSS SERP.
type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	Snippet string `xml:"description"`
}

func (b Bing) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(b.Endpoint, "/")
	if base == "" {
		base = "https://www.bing.com"
	}
	q := url.Values{"q": {query}, "count": {fmtInt(min(limit, 30))}}

	// Path 1: RSS — shortest and most stable. The first failure is not
	// fatal: Bing throttles fresh clients, so RSS is retried once after
	// a short pause before falling back to the heavy HTML SERP (whose
	// first fetch is frequently a slow warm-up with no session).
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		_, body, err := httpx.Get(ctx, base+"/search?"+q.Encode()+"&format=rss", serpTimeout, 1<<20)
		if err == nil {
			if res := parseBingRSS(body, limit); len(res) > 0 {
				return res, nil
			}
		}
	}

	// Path 2: HTML SERP with specific parser + generic fallback.
	endpoint := base + "/search?" + q.Encode() + "&setlang=en"
	res, err := fetchAndParse(ctx, "bing", endpoint, limit, parseBingHTML)
	if err != nil {
		return nil, fmt.Errorf("bing: %w", err)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("bing: no results parsed")
	}
	return res, nil
}

// parseBingRSS parses the RSS variant of Bing SERP (pure function,
// unit-testable without network).
func parseBingRSS(body []byte, limit int) []SearchResult {
	var feed struct {
		Channel struct {
			Items []rssItem `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil
	}
	var results []SearchResult
	for i, it := range feed.Channel.Items {
		if i >= limit {
			break
		}
		link := strings.TrimSpace(it.Link)
		if link == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		results = append(results, SearchResult{
			Source: "bing", URL: link, Title: strings.TrimSpace(it.Title),
			Snippet: stripTags(it.Snippet), Position: i + 1,
		})
	}
	return results
}

// parseBingHTML extracts organic results from the regular Bing SERP:
// <li class="b_algo"> with <h2><a href>…</a></h2> and a .b_caption <p>.
func parseBingHTML(body []byte) []SearchResult {
	root, err := htmlParse(body)
	if err != nil {
		return nil
	}
	var results []SearchResult
	pos := 0
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "li" && hasClass(n, "b_algo")
	}, func(li *html.Node) {
		if pos >= 25 {
			return
		}
		var link, title string
		forEachElement(li, func(c *html.Node) bool {
			return c.Type == html.ElementNode && c.Data == "a"
		}, func(a *html.Node) {
			if title != "" {
				return
			}
			href := attr(a, "href")
			if !strings.HasPrefix(href, "http") {
				return
			}
			txt := textOf(a)
			if len(txt) < 3 {
				return
			}
			link, title = href, txt
		})
		if link == "" || title == "" {
			return
		}
		pos++
		sr := SearchResult{Source: "bing", URL: link, Title: title, Position: pos}
		forEachElement(li, func(c *html.Node) bool {
			return c.Type == html.ElementNode && c.Data == "p"
		}, func(p *html.Node) {
			if sr.Snippet == "" {
				sr.Snippet = textOf(p)
			}
		})
		results = append(results, sr)
	})
	return results
}

// htmlParse is a tiny local alias so parse helpers stay uniform.
func htmlParse(body []byte) (*html.Node, error) {
	return html.Parse(strings.NewReader(string(body)))
}
