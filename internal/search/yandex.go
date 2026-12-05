// yandex.go — Yandex search. Verified live 2026-09: Yandex serves its
// "Verification" SmartCaptcha to ANY scripted HTTP client (clean
// Chrome UA, full browser headers) on yandex.com/.ru/ya.ru alike —
// the check is JS+behavioral. This source therefore routes through
// the shared browser first (a real Chromium passes the check and the
// results render in the DOM); the plain-HTTP parser remains as a
// fast fallback for networks where no captcha is served.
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

// Yandex scrapes https://yandex.com/search/?text=…
type Yandex struct {
	Endpoint string
	Browser  *browser.Manager
}

func (Yandex) Name() string { return "yandex" }

func (y Yandex) Search(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(y.Endpoint, "/")
	if base == "" {
		base = "https://yandex.com"
	}
	endpoint := base + "/search/?" + url.Values{"text": {query}}.Encode()

	// Path 1: real browser — the only reliable way through SmartCaptcha.
	if y.Browser != nil && y.Browser.Enabled() {
		var bres []SearchResult
		berr := y.Browser.Use(ctx, endpoint, func(p *rod.Page) error {
			bres = parseYandexDOM(p, limit)
			if len(bres) == 0 {
				// Captcha likely shown in the visible window — wait for a
				// manual solve once, then re-read the DOM.
				if ok, werr := waitCaptchaSolved(p, 45*time.Second); werr == nil && ok {
					bres = parseYandexDOM(p, limit)
				}
			}
			return nil
		})
		if berr == nil && len(bres) > 0 {
			dbgf("yandex browser path: %d results", len(bres))
			return bres, nil
		}
		if berr != nil {
			dbgf("yandex browser path failed: %v", berr)
		}
	}

	// Path 2: plain HTTP with the fallback parsing chain.
	res, err := fetchAndParse(ctx, "yandex", endpoint, limit, parseYandex)
	if err != nil {
		return nil, fmt.Errorf("yandex: %w", err)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("yandex: no results parsed (captcha?)")
	}
	return res, nil
}

// parseYandexDOM reads organic results from the live Yandex page.
func parseYandexDOM(p *rod.Page, limit int) []SearchResult {
	// Wait until either organic results or a captcha shows up.
	_ = p.WaitDOMStable(3*time.Second, 0.9)
	var out []SearchResult
	pos := 0
	seen := map[string]bool{}

	// Current layout: li.serp-item > a.organic__url. Legacy layouts
	// keep the organic__url class on the title anchor.
	links, err := p.Elements("li.serp-item a.organic__url, a.organic__url")
	if err != nil || len(links) == 0 {
		// SmartCaptcha interstitial?
		if has, _, _ := p.Has("iframe[src*='captcha']"); has {
			return nil
		}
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
		if err != nil || isYandexOwnHost(u.Host) || junkHost(u.Host) {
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
			Source: "yandex", URL: *href, Title: title, Position: pos,
		})
	}
	return out
}

// parseYandex extracts organic results from Yandex SERP:
// <li class="serp-item"> with <a class="organic__url"> and a
// <div class="organic__content-wrapper"> snippet.
func parseYandex(body []byte) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	if isYandexCaptcha(root) {
		return nil
	}
	var results []SearchResult
	pos := 0
	seen := map[string]bool{}
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "a" &&
			(hasClass(n, "organic__url") || hasClass(n, "Link") && strings.Contains(attr(n, "href"), "/search?"))
	}, func(a *html.Node) {
		if pos >= 25 {
			return
		}
		href := attr(a, "href")
		if !strings.HasPrefix(href, "http") {
			return
		}
		u, err := url.Parse(href)
		if err != nil || isYandexOwnHost(u.Host) || junkHost(u.Host) {
			return
		}
		title := textOf(a)
		if len(title) < 3 || seen[href] {
			return
		}
		seen[href] = true
		pos++
		results = append(results, SearchResult{
			Source: "yandex", URL: href, Title: title, Position: pos,
		})
	})
	return results
}

// isYandexOwnHost reports whether host belongs to Yandex itself
// (yandex.com and its subdomains, plus ya.ru).
func isYandexOwnHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	return isSERPOwnLink(h, "yandex.com") || h == "ya.ru" || strings.HasSuffix(h, ".ya.ru")
}

// isYandexCaptcha detects Yandex "Verification" / SmartCaptcha pages.
func isYandexCaptcha(root *html.Node) bool {
	found := false
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "title"
	}, func(n *html.Node) {
		t := strings.ToLower(textOf(n))
		if strings.Contains(t, "verification") || strings.Contains(t, "captcha") ||
			strings.Contains(t, "доступ ограничен") || strings.Contains(t, "подтвердите") {
			found = true
		}
	})
	return found
}
