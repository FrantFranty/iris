// extract_test.go covers the HTML-to-text extractor (§48): element
// stripping, junk-class removal, title/date extraction and truncation
// behavior of the fetch pipeline.
package fetch

import (
	"strings"
	"testing"
	"time"
)

func TestExtractBasicText(t *testing.T) {
	html := `<!DOCTYPE html>
	<html><head><title>Test Page</title></head>
	<body>
		<nav>Menu Home About</nav>
		<article>
			<h1>Heading One</h1>
			<p>This is the first paragraph of meaningful content.</p>
			<p>This is the second paragraph with more detail about the topic.</p>
		</article>
		<footer>Copyright 2024</footer>
	</body></html>`

	title, text, _ := Extract(html)
	if title != "Test Page" {
		t.Errorf("title = %q, want %q", title, "Test Page")
	}
	for _, want := range []string{"Heading One", "first paragraph", "second paragraph"} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q\ntext: %s", want, text)
		}
	}
	for _, unwanted := range []string{"Menu Home About", "Copyright 2024"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("text contains nav/footer content %q\ntext: %s", unwanted, text)
		}
	}
}

func TestExtractStripsScriptStyle(t *testing.T) {
	html := `<html><head><style>.x{color:red}</style></head>
	<body><script>var tracking = 1;</script>
	<p>Visible content paragraph that should survive extraction.</p>
	</body></html>`

	_, text, _ := Extract(html)
	for _, unwanted := range []string{"tracking", "color:red", "var "} {
		if strings.Contains(text, unwanted) {
			t.Errorf("text contains %q\ntext: %s", unwanted, text)
		}
	}
	if !strings.Contains(text, "Visible content paragraph") {
		t.Errorf("visible text missing\ntext: %s", text)
	}
}

func TestExtractJunkClasses(t *testing.T) {
	html := `<html><body>
	<div class="cookie-banner">We use cookies! Accept now</div>
	<div class="advert">Buy stuff now!</div>
	<p>Real article content lives here and is long enough.</p>
	</body></html>`

	_, text, _ := Extract(html)
	if strings.Contains(text, "cookies") || strings.Contains(text, "Buy stuff") {
		t.Errorf("junk classes not stripped\ntext: %s", text)
	}
}

func TestExtractPublishedDate(t *testing.T) {
	html := `<html><head>
	<meta property="article:published_time" content="2025-03-15T10:00:00Z">
	</head><body><article><p>Some dated article body text for the test.</p></article></body></html>`

	_, _, date := Extract(html)
	if date == nil {
		t.Fatal("published date not extracted from article:published_time meta")
	}
	want := time.Date(2025, 3, 15, 10, 0, 0, 0, time.UTC)
	if !date.Equal(want) {
		t.Errorf("date = %v, want %v", date.UTC(), want)
	}
}

func TestExtractDateOnlyDateLayout(t *testing.T) {
	html := `<html><head><meta name="date" content="2024-11-02"></head>
	<body><p>Body text of a page that only exposes a plain date.</p></body></html>`

	_, _, date := Extract(html)
	if date == nil || date.Format("2006-01-02") != "2024-11-02" {
		t.Fatalf("date = %v, want 2024-11-02", date)
	}
}

func TestExtractNoDateIsNil(t *testing.T) {
	_, _, date := Extract(`<html><body><p>No meta tags at all in this page.</p></body></html>`)
	if date != nil {
		t.Errorf("date = %v, want nil", date)
	}
}

func TestExtractTitleFromTitleTag(t *testing.T) {
	// No <title> → empty title, no crash.
	title, text, _ := Extract(`<html><body><p>Some body content only.</p></body></html>`)
	if title != "" {
		t.Errorf("title = %q, want empty", title)
	}
	if !strings.Contains(text, "Some body content") {
		t.Errorf("text missing body content: %s", text)
	}
}
