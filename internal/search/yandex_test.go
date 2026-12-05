package search

import "testing"

// Yandex organic results parse from serp-item markup; captcha pages
// yield nothing so the source reports an error instead of junk.
func TestParseYandex(t *testing.T) {
	page := `<html><body><ul class="serp-list">
<li class="serp-item"><a class="organic__url" href="https://example.org/y1">Yandex Result One Title</a>
<div class="organic__content-wrapper"><div class="organic__text">Snippet one text.</div></div></li>
<li class="serp-item"><a class="organic__url" href="https://example.com/y2">Yandex Result Two Title</a></li>
<li class="serp-item"><a class="organic__url" href="https://yandex.com/legal">Own legal link</a></li>
</ul></body></html>`
	res := parseYandex([]byte(page))
	if len(res) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(res), res)
	}
	if res[0].URL != "https://example.org/y1" || res[0].Title != "Yandex Result One Title" {
		t.Fatalf("bad first: %+v", res[0])
	}
}

func TestParseYandexCaptcha(t *testing.T) {
	page := `<html><head><title>Verification page</title></head><body></body></html>`
	if res := parseYandex([]byte(page)); len(res) != 0 {
		t.Fatalf("captcha page produced results: %+v", res)
	}
}
