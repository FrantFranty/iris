// mojeek.go scrapes Mojeek HTML results (www.mojeek.com/search?q=)
// — keyless independent engine, per task.md §4.
package search

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

type Mojeek struct{ Endpoint string }

func (Mojeek) Name() string { return "mojeek" }

func (m Mojeek) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(m.Endpoint, "/")
	if base == "" {
		base = "https://www.mojeek.com"
	}
	endpoint := base + "/search?q=" + url.QueryEscape(query)
	res, err := fetchAndParse(ctx, "mojeek", endpoint, limit, parseMojeek)
	if errors.Is(err, errBotPage) {
		return nil, fmt.Errorf("mojeek: captcha page returned (rate limited)")
	}
	if err != nil {
		return nil, fmt.Errorf("mojeek: %w", err)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("mojeek: no results parsed (layout changed or blocked)")
	}
	return res, nil
}

// parseMojeek extracts organic results: <li class="r"> (classic layout,
// inside ul.results / ul.results-standard) or <a class="ob"> wrappers.
func parseMojeek(body []byte) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	if isMojeekCaptcha(root) {
		return nil
	}

	var results []SearchResult
	pos := 0
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && (hasClass(n, "r") || hasClass(n, "result")) &&
			(n.Data == "li" || n.Data == "div")
	}, func(n *html.Node) {
		if pos >= 25 {
			return
		}
		var link, title, snippet string
		forEachElement(n, func(c *html.Node) bool {
			return c.Type == html.ElementNode && c.Data == "a"
		}, func(a *html.Node) {
			if title != "" {
				return
			}
			href := attr(a, "href")
			if !strings.HasPrefix(href, "http") || strings.Contains(href, "mojeek.com") {
				return
			}
			txt := textOf(a)
			if txt == "" {
				return
			}
			link = href
			title = txt
		})
		forEachElement(n, func(c *html.Node) bool {
			return c.Type == html.ElementNode && (hasClass(c, "s") || hasClass(c, "p"))
		}, func(s *html.Node) {
			if snippet == "" {
				snippet = textOf(s)
			}
		})
		if link == "" || title == "" {
			return
		}
		pos++
		results = append(results, SearchResult{
			Source: "mojeek", URL: link, Title: title,
			Snippet: snippet, Position: pos,
		})
	})
	return results
}

// isMojeekCaptcha detects Mojeek's anti-bot interstitial (<title>Captcha</title>)
// so the status chip shows the real reason instead of a generic parse failure.
func isMojeekCaptcha(root *html.Node) bool {
	found := false
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "title"
	}, func(n *html.Node) {
		if t := textOf(n); strings.Contains(strings.ToLower(t), "captcha") {
			found = true
		}
	})
	return found
}
