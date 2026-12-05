package search

import (
	"strings"
	"testing"
)

// GenericParse must turn a bare SERP into results: external links with
// titles survive, engine-internal links, ads and navigation are gone.
func TestGenericParseBasic(t *testing.T) {
	page := `<!doctype html><html><body>
		<nav><a href="/settings">Settings</a> <a href="/about">About</a></nav>
		<a href="/next">Next</a>
		<h3><a href="https://example.org/article-one">A Long Enough Article Title One</a></h3>
		<h3><a href="//example.com/article-two">A Long Enough Article Title Two</a></h3>
		<a href="https://www.bing.com/aclick?ld=x">Sponsored thing</a>
		<a href="https://ads.doubleclick.net/x">Ad</a>
		<a href="https://example.net/three">Next</a>
		<a href="#top">anchor</a>
	</body></html>`
	res := GenericParse([]byte(page), "bing", 20)
	if len(res) != 3 {
		t.Fatalf("got %d results, want 3: %+v", len(res), res)
	}
	if res[0].URL != "https://example.org/article-one" || res[0].Title == "" {
		t.Fatalf("bad first result: %+v", res[0])
	}
	// Protocol-relative link must be resolved to https.
	if !strings.HasPrefix(res[1].URL, "https://example.com/") {
		t.Fatalf("protocol-relative link not resolved: %q", res[1].URL)
	}
	if res[2].Title != "Next" && res[2].URL != "https://example.net/three" {
		t.Fatalf("nav filter dropped a real result or kept a nav link: %+v", res[2])
	}
	for _, r := range res {
		if strings.Contains(r.URL, "bing.com/aclick") || strings.Contains(r.URL, "doubleclick") {
			t.Fatalf("ad link leaked: %q", r.URL)
		}
		if r.Position == 0 {
			t.Fatalf("position not set: %+v", r)
		}
	}
}

// Engine-owned hosts must never appear in generic results.
func TestGenericParseFiltersOwnDomain(t *testing.T) {
	page := `<html><body>
		<a href="https://www.startpage.com/sp/search?query=x">Startpage search</a>
		<a href="https://sub.startpage.com/help">Help center</a>
		<a href="https://example.org/real">A Real External Result Link</a>
	</body></html>`
	res := GenericParse([]byte(page), "startpage", 20)
	if len(res) != 1 || !strings.Contains(res[0].URL, "example.org") {
		t.Fatalf("own-domain links not filtered: %+v", res)
	}
}

// Duplicate links collapse; short/garbage anchors are ignored.
func TestGenericParseDedupAndJunk(t *testing.T) {
	page := `<html><body>
		<a href="https://example.org/a">First Title Here</a>
		<a href="https://example.org/a">First Title Here</a>
		<a href="https://example.org/b">ab</a>
		<a href="javascript:void(0)">Click</a>
		<a href="/relative">Relative Link Ignored</a>
	</body></html>`
	res := GenericParse([]byte(page), "mojeek", 20)
	if len(res) != 1 {
		t.Fatalf("got %d results, want 1: %+v", len(res), res)
	}
}

// CAPTCHA/challenge pages must yield nothing (and fetchAndParse must
// report an error) so block pages never leak junk into rankings.
func TestBotPageDetection(t *testing.T) {
	pages := []string{
		`<html><head><title>Captcha</title></head><body><a href="https://example.org/x">Newsletter</a></body></html>`,
		`<html><head><title>tcp handshake at DuckDuckGo</title></head><body></body></html>`,
		`<html><head><title>Just a moment...</title></head><body></body></html>`,
	}
	for i, p := range pages {
		if res := GenericParse([]byte(p), "mojeek", 10); len(res) != 0 {
			t.Fatalf("page %d: bot page produced results: %+v", i, res)
		}
	}
}

// Strategy 4: JS-only SERPs hydrate from embedded JSON state; the
// extractor must recover url+title objects from application/json
// scripts and JSON.stringify payloads.
func TestJSONStateResults(t *testing.T) {
	page := `<!doctype html><html><head><title>Search</title></head><body><div id="app"></div>
<script type="application/json" data-state="results">{"v":1,"items":[
  {"url":"https://example.org/one","title":"JSON Result One","description":"desc one"},
  {"url":"https://example.com/two","title":"JSON Result Two","description":"desc two"}
]}</script>
<script>var s = JSON.stringify({"deep":{"url":"https://example.net/three","title":"Stringify Result Three"}});</script>
</body></html>`
	res := jsonStateResults([]byte(page), "startpage", 10)
	if len(res) != 3 {
		t.Fatalf("got %d results, want 3: %+v", len(res), res)
	}
	if res[0].URL != "https://example.org/one" || res[0].Title != "JSON Result One" || res[0].Snippet != "desc one" {
		t.Fatalf("bad first: %+v", res[0])
	}
	if res[2].URL != "https://example.net/three" {
		t.Fatalf("stringify payload not extracted: %+v", res[2])
	}
}

// Engine-own URLs inside JSON state must be filtered like HTML links.
func TestJSONStateFiltersOwnDomain(t *testing.T) {
	page := `<script type="application/json">{"r":[
	 {"url":"https://www.startpage.com/sp/search","title":"Internal"},
	 {"url":"https://example.org/ok","title":"Real Result"}
]}</script>`
	res := jsonStateResults([]byte(page), "startpage", 10)
	if len(res) != 1 || res[0].URL != "https://example.org/ok" {
		t.Fatalf("own-domain links not filtered: %+v", res)
	}
}
