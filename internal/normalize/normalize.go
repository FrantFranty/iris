// Package normalize provides URL and text normalization used before
// deduplication and ranking (task.md §8).
package normalize

import (
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"
)

// trackingParams are query parameters that never affect page identity.
var trackingParams = map[string]bool{
	"utm_source": true, "utm_medium": true, "utm_campaign": true,
	"utm_term": true, "utm_content": true, "utm_id": true,
	"gclid": true, "fbclid": true, "msclkid": true, "dclid": true,
	"yclid": true, "igshid": true, "ref": true, "ref_src": true,
	"ref_url": true, "source": true, "from": true, "sid": true,
	"sessionid": true, "phpsessid": true, "jsessionid": true,
	"share": true, "sh": true, "s": true, "t": true,
}

// defaultPorts are removed during normalization (keyed by scheme).
var defaultPorts = map[string]string{"http": "80", "https": "443"}

// URL returns the canonical form of a URL: lowercase scheme/host, no
// fragment, tracking parameters stripped, default ports removed,
// trailing slash normalized, meaning-preserving query params kept,
// path percent-escapes normalized.
func URL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return strings.TrimRight(raw, "/")
	}
	u.Fragment = ""
	u.User = nil
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)

	// Strip default port.
	if host, port, ok := strings.Cut(u.Host, ":"); ok && defaultPorts[u.Scheme] == port {
		u.Host = host
	}

	// Normalize path: keep as-is but collapse trailing slash except root.
	u.Path = strings.TrimSuffix(u.Path, "/")
	if u.Path == "" && !strings.HasSuffix(u.RawPath, "/") {
		u.Path = "/"
	}

	// Filter query params.
	q := u.Query()
	kept := url.Values{}
	for k, vs := range q {
		if trackingParams[strings.ToLower(k)] {
			continue
		}
		for _, v := range vs {
			kept.Add(k, v)
		}
	}
	u.RawQuery = kept.Encode()
	return u.String()
}

// Host returns the lowercase hostname of a URL (empty on parse error).
func Host(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// Domain returns the registrable-looking domain (last two labels).
// It is a lightweight heuristic, not full PSL handling.
func Domain(raw string) string {
	host := Host(raw)
	host = strings.TrimPrefix(host, "www.")
	parts := strings.Split(host, ".")
	if len(parts) <= 2 {
		return host
	}
	// Treat common two-level TLDs as one label.
	twoLevel := map[string]bool{"co.uk": true, "org.uk": true, "ac.uk": true,
		"com.au": true, "co.jp": true, "com.br": true, "co.in": true,
		"com.tr": true, "org.ru": true, "com.ru": true, "net.ru": true}
	n := len(parts)
	if twoLevel[strings.Join(parts[n-2:], ".")] && n >= 3 {
		return strings.Join(parts[n-3:], ".")
	}
	return strings.Join(parts[n-2:], ".")
}

// Text lowercases, collapses whitespace, and strips punctuation-heavy
// noise for fuzzy comparisons.
func Text(s string) string {
	f := strings.NewReplacer("«", " ", "»", " ", "“", " ", "”", " ",
		"„", " ", "’", "'", "–", "-", "—", "-")
	s = f.Replace(strings.ToLower(s))
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r >= 'а' && r <= 'я',
			r >= 'А' && r <= 'Я', unicodeIsCyrillicIO(r):
			b.WriteRune(r)
			lastSpace = false
		default:
			if !lastSpace {
				b.WriteRune(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func unicodeIsCyrillicIO(r rune) bool { return r == 'ё' || r == 'Ё' }

// Truncate cuts s to at most maxBytes bytes without splitting a UTF-8
// rune, so multibyte characters (e.g. Cyrillic text sent to the LLM)
// stay intact. A byte-slice cut would produce broken characters
// (bug found in review).
func Truncate(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := s[:maxBytes]
	for len(cut) > 0 {
		r, size := utf8.DecodeLastRuneInString(cut)
		if r != utf8.RuneError || size != 1 {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return cut
}

// Tokens splits normalized text into unique tokens.
func Tokens(s string) []string {
	fields := strings.Fields(Text(s))
	set := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if _, ok := set[f]; !ok {
			set[f] = struct{}{}
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}
