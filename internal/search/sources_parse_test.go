package search

import (
	"encoding/json"
	"testing"
)

const bingRSSSample = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>q: test</title>
<item><title>First Result Title</title><link>https://example.org/first</link><description>Snippet &lt;b&gt;one&lt;/b&gt; text</description></item>
<item><title>Second Result Title</title><link>https://example.com/second</link><description>Snippet two</description></item>
</channel></rss>`

// RSS path: exact, stable contract — titles/links/snippets in order.
func TestParseBingRSS(t *testing.T) {
	res := parseBingRSS([]byte(bingRSSSample), 10)
	if len(res) != 2 {
		t.Fatalf("got %d results, want 2", len(res))
	}
	if res[0].URL != "https://example.org/first" || res[0].Title != "First Result Title" {
		t.Fatalf("bad first: %+v", res[0])
	}
	if res[0].Snippet != "Snippet one text" {
		t.Fatalf("snippet entities not decoded: %q", res[0].Snippet)
	}
	if res[1].Position != 2 {
		t.Fatalf("positions not assigned: %+v", res[1])
	}
}

const bingHTMLSample = `<html><body><ol id="b_results">
<li class="b_algo"><h2><a href="https://example.org/one">One Title</a></h2>
<div class="b_caption"><p>One snippet text.</p></div></li>
<li class="b_algo"><h2><a href="https://example.com/two">Two Title</a></h2>
<div class="b_caption"><p>Two snippet text.</p></div></li>
</ol></body></html>`

// HTML path: b_algo containers parsed, snippets attached.
func TestParseBingHTML(t *testing.T) {
	res := parseBingHTML([]byte(bingHTMLSample))
	if len(res) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(res), res)
	}
	if res[0].URL != "https://example.org/one" || res[0].Snippet == "" {
		t.Fatalf("bad first: %+v", res[0])
	}
	if res[1].Title != "Two Title" {
		t.Fatalf("bad second: %+v", res[1])
	}
}

// Bing fallback chain: garbage HTML yields nothing from specific
// parsers, but GenericParse must still rescue external links.
func TestBingGenericFallback(t *testing.T) {
	page := `<html><body><div class="b_ad"><a href="https://ads.example.com/x">Ad</a></div>
	<main><a href="https://example.org/saved">Generic Fallback Rescue Title</a></main></body></html>`
	specific := parseBingHTML([]byte(page))
	if len(specific) != 0 {
		t.Fatalf("specific parser should find nothing here: %+v", specific)
	}
	res := GenericParse([]byte(page), "bing", 10)
	if len(res) != 1 || res[0].URL != "https://example.org/saved" {
		t.Fatalf("generic fallback failed: %+v", res)
	}
}

// Marginalia JSON parsing: array order → positions, description → snippet.
func TestParseMarginalia(t *testing.T) {
	payload, _ := json.Marshal(map[string]any{
		"results": []map[string]any{
			{"url": "https://example.org/m1", "title": "M One", "description": "desc one", "quality": 0.9},
			{"url": "https://example.org/m2", "title": "M Two", "description": "desc two", "quality": 0.5},
		},
	})
	res := parseMarginalia(payload, 10)
	if len(res) != 2 {
		t.Fatalf("got %d results, want 2", len(res))
	}
	if res[0].URL != "https://example.org/m1" || res[0].Snippet != "desc one" {
		t.Fatalf("bad first: %+v", res[0])
	}
}

// DDG html-endpoint parser: uddg-wrapped links resolved, snippets attached.
func TestParseDDGHTML(t *testing.T) {
	page := `<html><body>
	<div class="result"><h2><a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.org%2Fddg1&amp;rut=x">DDG One</a></h2>
	<a class="result__snippet">Snippet one.</a></div>
	<div class="result"><h2><a class="result__a" href="https://example.com/ddg2">DDG Two</a></h2>
	<a class="result__snippet">Snippet two.</a></div>
	</body></html>`
	res := parseDDGHTML([]byte(page))
	if len(res) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(res), res)
	}
	if res[0].URL != "https://example.org/ddg1" {
		t.Fatalf("uddg link not resolved: %q", res[0].URL)
	}
	if res[0].Snippet != "Snippet one." {
		t.Fatalf("snippet missing: %+v", res[0])
	}
}

// Startpage parser: w-gl__result containers.
func TestParseStartpage(t *testing.T) {
	page := `<html><body>
	<div class="w-gl__result"><a href="https://example.org/sp1">Startpage One Title</a>
	<div class="w-gl__description">Sp snippet one.</div></div>
	<div class="w-gl__result"><a href="https://www.startpage.com/own">Own link ignored</a></div>
	</body></html>`
	res := parseStartpage([]byte(page))
	if len(res) != 1 {
		t.Fatalf("got %d results, want 1: %+v", len(res), res)
	}
	if res[0].URL != "https://example.org/sp1" || res[0].Snippet != "Sp snippet one." {
		t.Fatalf("bad first: %+v", res[0])
	}
}

// Ecosia parser: result__link anchors.
func TestParseEcosia(t *testing.T) {
	page := `<html><body>
	<a class="result__link" href="https://example.org/e1">Ecosia One Title</a>
	<a class="result__link" href="https://www.ecosia.org/own">Own</a>
	</body></html>`
	res := parseEcosia([]byte(page))
	if len(res) != 1 || res[0].URL != "https://example.org/e1" {
		t.Fatalf("bad results: %+v", res)
	}
}
