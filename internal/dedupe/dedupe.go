// dedupe.go merges duplicate and near-duplicate search results (§9):
// level 1 — normalized URL equality; level 2 — fuzzy matching on
// normalized title, same domain+path, and snippet Jaccard similarity.
package dedupe

import (
	"net/url"
	"sort"

	"github.com/FrantFranty/iris/internal/normalize"
	"github.com/FrantFranty/iris/internal/search"
)

// jaccard returns token-set similarity between two strings.
func jaccard(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	set := make(map[string]struct{}, len(a)+len(b))
	for _, t := range a {
		set[t] = struct{}{}
	}
	inter := 0
	for _, t := range b {
		if _, ok := set[t]; ok {
			inter++
		} else {
			set[t] = struct{}{}
		}
	}
	union := len(set)
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// samePage compares two normalized URLs structurally: identical
// domain+path (ignoring harmless query differences) counts as one page
// for level-2 detection.
func samePage(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return false
	}
	return ua.Host == ub.Host && ua.Path == ub.Path
}

// Merge deduplicates results: exact normalized-URL matches merge into
// one result; near-duplicates (title Jaccard ≥ 0.9 on the same domain,
// or identical title with empty snippets) merge too. The first
// occurrence wins as canonical; all contributing sources are recorded
// and their RRF votes are summed into the canonical copy, so every
// engine's contribution survives the merge (§11).
func Merge(results []search.SearchResult) []search.SearchResult {
	type acc struct {
		idx int
	}
	byURL := make(map[string]*acc, len(results))
	merged := make([]search.SearchResult, 0, len(results))

	// Canonical order: process higher positions first so that the
	// canonical copy of a duplicate is a top-ranked one.
	sorted := make([]search.SearchResult, len(results))
	copy(sorted, results)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Position < sorted[j].Position
	})

	var titles [][]string
	for _, r := range sorted {
		normURL := normalize.URL(r.URL)
		if normURL == "" {
			continue
		}
		if a, ok := byURL[normURL]; ok {
			m := &merged[a.idx]
			if !containsSource(m.Sources, r.Source) {
				m.Sources = append(m.Sources, r.Source)
			}
			m.SourceCount = len(m.Sources)
			m.RRFScore += r.RRFScore // keep every engine's RRF vote (§11)
			if m.Snippet == "" && r.Snippet != "" {
				m.Snippet = r.Snippet
			}
			if r.PublishedAt != nil && m.PublishedAt == nil {
				m.PublishedAt = r.PublishedAt
			}
			continue
		}

		// Level 2: fuzzy near-duplicate.
		toks := normalize.Tokens(r.Title)
		dupOf := -1
		for i := range merged {
			m := &merged[i]
			if m.Domain != "" && r.Domain != "" && m.Domain != r.Domain {
				continue
			}
			titleSim := jaccard(toks, titles[i])
			if titleSim >= 0.9 && samePage(normalize.URL(m.URL), normURL) {
				dupOf = i
				break
			}
			if titleSim >= 0.95 && normalize.Domain(m.URL) == normalize.Domain(r.URL) {
				dupOf = i
				break
			}
		}
		if dupOf >= 0 {
			m := &merged[dupOf]
			if !containsSource(m.Sources, r.Source) {
				m.Sources = append(m.Sources, r.Source)
			}
			m.SourceCount = len(m.Sources)
			m.RRFScore += r.RRFScore // keep every engine's RRF vote (§11)
			continue
		}

		r.URL = normURL
		r.Sources = []string{r.Source}
		r.SourceCount = 1
		byURL[normURL] = &acc{idx: len(merged)}
		merged = append(merged, r)
		titles = append(titles, toks)
	}
	return merged
}

func containsSource(srcs []string, s string) bool {
	for _, x := range srcs {
		if x == s {
			return true
		}
	}
	return false
}
