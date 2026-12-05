// extract.go converts downloaded HTML into readable text (§23):
// strips script/style/nav/footer/aside elements, prefers article-like
// content, extracts the page title and meta publication dates for the
// freshness fallback (§16).
package fetch

import (
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// skipTags are removed entirely from extraction.
var skipTags = map[string]bool{
	"script": true, "style": true, "noscript": true, "svg": true,
	"nav": true, "footer": true, "header": true, "aside": true,
	"form": true, "iframe": true, "button": true, "select": true,
	"template": true, "dialog": true,
}

// junkClass fragments mark cookie banners, ads, sidebars etc.
var junkClass = []string{
	"cookie", "banner", "advert", "ads-", "-ads", "ads_", "sponsor",
	"sidebar", "footer", "header", "menu", "nav", "social", "share",
	"subscribe", "newsletter", "popup", "modal", "comment", "breadcrumb",
	"related", "recommend", "promo", "tracking", "widget",
}

func classIsJunk(class string) bool {
	cl := strings.ToLower(class)
	for _, j := range junkClass {
		if strings.Contains(cl, j) {
			return true
		}
	}
	return false
}

// skipNode decides whether an element subtree is dropped.
func skipNode(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if skipTags[n.Data] {
		return true
	}
	return classIsJunk(attrValue(n, "class")) || classIsJunk(attrValue(n, "id")) ||
		strings.HasPrefix(attrValue(n, "role"), "banner") ||
		attrValue(n, "aria-hidden") == "true"
}

func attrValue(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

// Extract returns (title, readable text, published date) from HTML.
func Extract(body string) (string, string, *time.Time) {
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return "", "", nil
	}

	title := ""
	var date *time.Time

	// Meta tags: title fallback + publication dates (§16).
	var walkMeta func(n *html.Node)
	walkMeta = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "meta":
				name := strings.ToLower(attrValue(n, "name"))
				prop := strings.ToLower(attrValue(n, "property"))
				val := attrValue(n, "content")
				if val != "" {
					switch {
					case name == "date" || prop == "article:published_time" ||
						name == "pubdate" || name == "dc.date" ||
						name == "datepublished" || prop == "og:article:published_time":
						if t := parseDate(val); t != nil && date == nil {
							date = t
						}
					}
				}
			case "title":
				if title == "" && n.FirstChild != nil {
					title = strings.TrimSpace(n.FirstChild.Data)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walkMeta(c)
		}
	}
	walkMeta(root)

	// Prefer semantic containers: article, main, or [role=main].
	contentRoot := findContentRoot(root)
	text := collectText(contentRoot)
	if len(text) < 300 {
		// Fallback: whole body text.
		text = collectText(root)
	}
	text = collapseSpace(text)
	return title, text, date
}

func findContentRoot(root *html.Node) *html.Node {
	var best *html.Node
	var find func(n *html.Node)
	find = func(n *html.Node) {
		if n.Type == html.ElementNode && best == nil {
			if n.Data == "article" || n.Data == "main" ||
				attrValue(n, "role") == "main" ||
				classIsExact(n, "post-content", "article-content", "entry-content",
					"post-body", "article-body", "content") {
				best = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(root)
	if best == nil {
		return root
	}
	return best
}

func classIsExact(n *html.Node, classes ...string) bool {
	cl := attrValue(n, "class")
	for _, c := range strings.Fields(cl) {
		for _, want := range classes {
			if c == want {
				return true
			}
		}
	}
	return false
}

// collectText gathers block-level text with paragraph separation.
func collectText(n *html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node) bool
	walk = func(n *html.Node) bool {
		if skipNode(n) {
			return false // prune subtree
		}
		if n.Type == html.TextNode {
			t := strings.TrimSpace(n.Data)
			if t != "" {
				b.WriteString(t)
				b.WriteString(" ")
			}
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "p", "div", "br", "li", "h1", "h2", "h3", "h4", "h5", "h6",
				"tr", "section", "blockquote", "pre":
				b.WriteString("\n")
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		return true
	}
	walk(n)
	return b.String()
}

var spaceRe = regexp.MustCompile(`[ \t]+`)
var nlRe = regexp.MustCompile(`\n\s*\n+`)

func collapseSpace(s string) string {
	s = spaceRe.ReplaceAllString(s, " ")
	s = nlRe.ReplaceAllString(s, "\n")
	return strings.TrimSpace(s)
}

// dateLayouts covers common meta date formats.
var dateLayouts = []string{
	time.RFC3339, "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05",
	"2006-01-02 15:04:05", "2006-01-02", "02.01.2006", "January 2, 2006",
	"2 January 2006", "Mon, 02 Jan 2006 15:04:05 MST", "Mon, 02 Jan 2006 15:04:05 -0700",
}

func parseDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	// Try ISO-like prefix: 2024-05-01T...
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return &t
		}
	}
	return nil
}
