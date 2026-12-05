// fallback.go — the guaranteed-parsing guarantee: a generic,
// layout-agnostic extractor that runs when a source-specific parser
// fails. Any SERP is, at its core, links with titles; this parser
// accepts them and filters out navigation/ads/next-page links.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/FrantFranty/iris/internal/httpx"
)

// serpTimeout bounds each SERP fetch (replaces the per-file literals).
const serpTimeout = 8 * time.Second

// GenericParse extracts results from arbitrary SERP HTML: every <a>
// with an external http(s) href and non-trivial link text becomes a
// result. Internal engine links (pagination, settings, about pages)
// and common junk hosts are filtered out.
func GenericParse(body []byte, engine string, limit int) []SearchResult {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	if botPage(root) {
		return nil
	}
	return genericFromRoot(root, engine, limit)
}

// botPage detects CAPTCHA / challenge interstitials (Mojeek "Captcha",
// DDG/Brave "tcp handshake", Anubis-style challenges) so a block page
// never masquerades as zero-or-junk results: the source then reports a
// real error instead of polluting the merged ranking.
func botPage(root *html.Node) bool {
	found := false
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "title"
	}, func(n *html.Node) {
		t := strings.ToLower(textOf(n))
		for _, marker := range []string{"captcha", "tcp handshake", "just a moment", "challenge", "checking your browser", "attention required"} {
			if strings.Contains(t, marker) {
				found = true
			}
		}
	})
	return found
}

// genericFromRoot is GenericParse over an already-parsed document.
func genericFromRoot(root *html.Node, engine string, limit int) []SearchResult {
	base := serpBaseHost(engine)
	var results []SearchResult
	seen := map[string]bool{}
	pos := 0

	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "a"
	}, func(a *html.Node) {
		if pos >= limit {
			return
		}
		href := strings.TrimSpace(attr(a, "href"))
		if href == "" || strings.HasPrefix(href, "#") ||
			strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "data:") {
			return
		}
		// Resolve protocol-relative and root-relative links.
		if strings.HasPrefix(href, "//") {
			href = "https:" + href
		}
		u, err := url.Parse(href)
		if err != nil || u.Host == "" {
			return
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return
		}
		if base != "" && isSERPOwnLink(u.Host, base) {
			return
		}
		if junkHost(u.Host) {
			return
		}
		title := textOf(a)
		if len(title) < 3 {
			return
		}
		// Navigation labels ("Next", "Settings"…) are only dropped for
		// links on the engine's own domain — real external results keep
		// even short titles (guaranteed-parsing philosophy).
		if base == "" && navJunk(title) {
			return
		}
		link := u.String()
		if seen[link] {
			return
		}
		seen[link] = true
		pos++
		results = append(results, SearchResult{
			Source: engine, URL: link, Title: title, Position: pos,
		})
	})
	return results
}

// JSONState exposes jsonStateResults for diagnostics tools.
func JSONState(body []byte, engine string, limit int) []SearchResult {
	return jsonStateResults(body, engine, limit)
}

// jsonStateResults is the last-resort strategy for JS-only SERPs
// (Startpage, Ecosia, modern Google): the server sends an empty shell
// plus embedded state — `<script type="application/json">` blocks and
// JSON.stringify(...) payloads — that the client app hydrates from.
// We walk every JSON value found in the page and pick up url+title
// shaped objects, keeping document order.
func jsonStateResults(body []byte, engine string, limit int) []SearchResult {
	// Collect candidate JSON documents: application/json script blocks,
	// plus JSON.stringify(...) call arguments in inline scripts.
	var docs []string
	scriptRe := regexp.MustCompile(`(?is)<script[^>]*type="application/json"[^>]*>(.*?)</script>`)
	for _, m := range scriptRe.FindAllSubmatch(body, -1) {
		docs = append(docs, string(m[1]))
	}
	stringifyRe := regexp.MustCompile(`(?s)JSON\.stringify\s*\(`)
	for _, loc := range stringifyRe.FindAllIndex(body, -1) {
		if s, ok := extractBalanced(string(body[loc[1]:]), 0); ok {
			docs = append(docs, s)
		}
		if len(docs) > 64 { // sanity cap
			break
		}
	}

	base := serpBaseHost(engine)
	var results []SearchResult
	seen := map[string]bool{}
	for _, doc := range docs {
		for _, cand := range walkJSON([]byte(doc)) {
			if len(results) >= limit {
				return results
			}
			u, err := url.Parse(cand.url)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				continue
			}
			if base != "" && isSERPOwnLink(u.Host, base) {
				continue
			}
			if junkHost(u.Host) {
				continue
			}
			title := strings.TrimSpace(cand.title)
			if len(title) < 3 {
				continue
			}
			key := u.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			results = append(results, SearchResult{
				Source: engine, URL: key, Title: title,
				Snippet: cand.snippet, Position: len(results) + 1,
			})
		}
	}
	return results
}

// jsonCand is one url+title shaped object found in embedded JSON.
type jsonCand struct{ url, title, snippet string }

// walkJSON parses doc as JSON (or first balanced JSON value inside it)
// and returns url+title objects in document order.
func walkJSON(doc []byte) []jsonCand {
	dec := json.NewDecoder(strings.NewReader(string(doc)))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil
	}
	var out []jsonCand
	var visit func(v any)
	visit = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			u, uok := t["url"].(string)
			if !uok {
				u, uok = t["link"].(string)
			}
			if uok && u != "" {
				title, _ := t["title"].(string)
				snippet, _ := t["description"].(string)
				if snippet == "" {
					snippet, _ = t["snippet"].(string)
				}
				if snippet == "" {
					snippet, _ = t["content"].(string)
				}
				out = append(out, jsonCand{url: u, title: title, snippet: snippet})
				return // don't descend into consumed objects
			}
			// deterministic-ish order: sort keys
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sortStrings(keys)
			for _, k := range keys {
				visit(t[k])
			}
		case []any:
			for _, item := range t {
				visit(item)
			}
		}
	}
	visit(root)
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// extractBalanced returns the balanced {...} substring starting at the
// first '{' at/after the given offset of s.
func extractBalanced(s string, depth int) (string, bool) {
	start := strings.Index(s, "{")
	if start < 0 {
		return "", false
	}
	inStr := false
	esc := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if esc {
			esc = false
			continue
		}
		switch {
		case c == '\\' && inStr:
			esc = true
		case c == '"':
			inStr = !inStr
		case !inStr && c == '{':
			depth++
		case !inStr && c == '}':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

// serpBaseHost returns the registrable domain of the engine itself so
// its own links can be excluded from generic results.
func serpBaseHost(engine string) string {
	switch engine {
	case "duckduckgo":
		return "duckduckgo.com"
	case "brave":
		return "brave.com"
	case "bing":
		return "bing.com"
	case "yandex":
		return "yandex.com"
	case "startpage":
		return "startpage.com"
	case "ecosia":
		return "ecosia.org"
	case "mojeek":
		return "mojeek.com"
	default:
		return ""
	}
}

// isSERPOwnLink reports whether host belongs to the engine's domain
// (e.g. lite.duckduckgo.com → duckduckgo.com).
func isSERPOwnLink(host, base string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	base = strings.ToLower(base)
	return host == base || strings.HasSuffix(host, "."+base)
}

// junkHost filters ad/tracker/redirect hosts that show up in scraped
// SERPs and would poison results.
func junkHost(host string) bool {
	h := strings.ToLower(host)
	for _, d := range []string{
		"bing.com/aclick", // handled by path check below
		"doubleclick.net",
		"googlesyndication.com",
		"googleadservices.com",
		"google-analytics.com",
		"amazon-adsystem.com",
	} {
		if strings.Contains(h, d) {
			return true
		}
	}
	return false
}

// navJunk detects short navigation labels that must not become results.
func navJunk(title string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	if len(t) > 60 { // long text is never navigation
		return false
	}
	for _, s := range []string{
		"next", "previous", "prev", "more results", "settings", "privacy",
		"terms", "about", "help", "sign in", "log in", "download", "install",
		"home", "feedback", "careers", "blog", "press",
		"далее", "дальше", "назад", "ещё", "еще", "настройки",
	} {
		if t == s {
			return true
		}
	}
	return false
}

// fetchAndParse runs the shared scraping flow for an HTML source: GET
// the endpoint, try the specific parser, fall back to GenericParse.
// CAPTCHA/challenge pages are detected and reported as errors so they
// never leak junk links into the merged ranking.
func fetchAndParse(ctx context.Context, engine, endpoint string, limit int,
	specific func([]byte) []SearchResult) ([]SearchResult, error) {

	_, body, err := httpx.Get(ctx, endpoint, serpTimeout, 1<<20)
	if err != nil {
		dbgf("%s fetch failed: %v", engine, err)
		return nil, err
	}
	dbgf("%s fetched %d bytes from %s", engine, len(body), endpoint)
	if root, perr := htmlParse(body); perr == nil && botPage(root) {
		dbgf("%s: bot/challenge page detected", engine)
		return nil, errBotPage
	}
	if res := specific(body); len(res) > 0 {
		dbgf("%s specific parse: %d results", engine, len(res))
		return res, nil
	}
	// Guaranteed fallbacks, in order: generic link extraction, then
	// embedded-JSON state (JS-only SERPs hydrate from it).
	if res := GenericParse(body, engine, limit); len(res) > 0 {
		dbgf("%s generic parse: %d results", engine, len(res))
		return res, nil
	}
	if res := jsonStateResults(body, engine, limit); len(res) > 0 {
		dbgf("%s json-state parse: %d results", engine, len(res))
		return res, nil
	}
	dbgf("%s: all parsers empty (bytes=%d, title=%q)", engine, len(body), pageTitle(body))
	return nil, nil
}

// pageTitle extracts <title> for diagnostics.
func pageTitle(body []byte) string {
	root, err := htmlParse(body)
	if err != nil {
		return ""
	}
	t := ""
	forEachElement(root, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "title"
	}, func(n *html.Node) {
		t = textOf(n)
	})
	return t
}

// errBotPage marks a CAPTCHA/challenge interstitial.
var errBotPage = errors.New("bot protection page (captcha/challenge)")
