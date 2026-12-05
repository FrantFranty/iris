package search

import (
	"os"
	"strings"
	"testing"
)

// Regression test: the live DuckDuckGo Lite page (saved 2026-09-17)
// must yield 10 results. This guards the walk() fix in html.go —
// when walk only visited element nodes, textOf returned "" for every
// anchor and the parser reported "no results parsed".
func TestParseDDGLiveFixture(t *testing.T) {
	data, err := os.ReadFile("testdata_ddg.html")
	if err != nil {
		t.Skip("fixture not available")
	}
	res := parseDDGLite(data, 10)
	if len(res) != 10 {
		t.Fatalf("parsed %d results, want 10", len(res))
	}
	if res[0].URL == "" || res[0].Title == "" {
		t.Fatalf("first result incomplete: %+v", res[0])
	}
	if !strings.HasPrefix(res[0].URL, "https://") {
		t.Fatalf("first result URL not resolved to https: %q", res[0].URL)
	}
	if res[0].Snippet == "" {
		t.Fatal("first result has no snippet")
	}
}
