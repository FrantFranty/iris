// Package search — minimal HTML node-walking helpers for scraping
// search engine result pages. Uses golang.org/x/net/html only.
package search

import (
	"golang.org/x/net/html"
	"strings"
)

// attr returns the value of an attribute of a node.
func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

// hasClass reports whether the node's class attribute contains cls.
func hasClass(n *html.Node, cls string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == cls {
			return true
		}
	}
	return false
}

// walk visits n and its subtree in depth order, calling fn on every
// node — element AND text nodes. Return false from fn to prune the
// subtree. Callers filter node types themselves: textOf depends on
// receiving text nodes here (bug fix: previously only element nodes
// reached the callback, so textOf always returned "" and any scraper
// that requires a non-empty title produced zero results).
func walk(n *html.Node, fn func(n *html.Node) bool) {
	if n == nil {
		return
	}
	if !fn(n) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}

// textOf collects the visible text of a subtree, whitespace-collapsed.
func textOf(n *html.Node) string {
	var b strings.Builder
	walk(n, func(c *html.Node) bool {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
		return true
	})
	return strings.Join(strings.Fields(b.String()), " ")
}

// forEachElement visits every element matching the predicate.
func forEachElement(root *html.Node, pred func(n *html.Node) bool, fn func(n *html.Node)) {
	walk(root, func(n *html.Node) bool {
		if pred(n) {
			fn(n)
		}
		return true
	})
}
