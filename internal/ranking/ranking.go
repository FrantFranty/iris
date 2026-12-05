// ranking.go implements balanced result ranking (§10–§19): RRF fusion
// as the main signal, source agreement bonus, lightweight domain
// quality, query-sensitive freshness, and an MMR-style diversity
// selection pass instead of a weighted diversity component.
package ranking

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/FrantFranty/iris/internal/search"
)

// Weights controls the final-score mix (§18).
type Weights struct {
	RRF          float64
	Agreement    float64
	Quality      float64
	Freshness    float64
	DiversityP   float64 // per-repeat-domain penalty for MMR pass
	DiversityCap int     // max repeats of one domain allowed before hard skip
}

// DefaultWeights matches task.md §18 starting values.
func DefaultWeights() Weights {
	return Weights{RRF: 0.50, Agreement: 0.30, Quality: 0.15, Freshness: 0.05,
		DiversityP: 0.15, DiversityCap: 3}
}

const rrfK = 60 // §11

// RRF computes reciprocal rank fusion over per-source position lists,
// multiplied by per-source weights (§12).
func RRF(results []search.SearchResult, weights map[string]float64) {
	for i := range results {
		w := weights[results[i].Source]
		if w == 0 {
			w = 1.0
		}
		results[i].RRFScore += w / float64(rrfK+results[i].Position)
	}
	// Aggregate RRF across duplicates is done by dedupe merging sources;
	// here each entry is already unique, so sum contributions from all
	// sources the result appeared in by matching normalized URL.
}

// AggregateRRF sums RRF contributions of duplicate entries per URL and
// normalizes to [0,1] against a reference max (rank 1 in every source).
func AggregateRRF(results []search.SearchResult) {
	byURL := make(map[string]int)
	for i := range results {
		key := results[i].URL
		if j, ok := byURL[key]; ok {
			results[j].RRFScore += results[i].RRFScore
			results[i].RRFScore = 0 // mark as merged
		} else {
			byURL[key] = i
		}
	}
	max := 0.0
	for i := range results {
		if results[i].RRFScore > max {
			max = results[i].RRFScore
		}
	}
	if max > 0 {
		for i := range results {
			results[i].RRFScore /= max
		}
	}
}

// --- Agreement (§13) ---

func Agreement(results []search.SearchResult, enabledSources int) {
	for i := range results {
		n := results[i].SourceCount
		if n < 1 {
			n = 1
		}
		results[i].AgreementScore = math.Min(float64(n)/float64(max(enabledSources, 1)), 1.0)
	}
}

// --- Domain quality (§14, §15) ---

var highQualityTLD = regexp.MustCompile(`\.(gov|edu|gov\.uk|edu\.au|ac\.uk)$`)

var knownGoodDomains = map[string]float64{
	"wikipedia.org": 0.95, "developer.mozilla.org": 0.95, "mozilla.org": 0.9,
	"python.org": 0.95, "go.dev": 0.95, "golang.org": 0.95, "rust-lang.org": 0.95,
	"github.com": 0.85, "gitlab.com": 0.8, "stackoverflow.com": 0.85,
	"stackexchange.com": 0.85, "arxiv.org": 0.9, "nature.com": 0.9,
	"mit.edu": 0.95, "stanford.edu": 0.95, "docs.python.org": 0.95,
	"redis.io": 0.9, "postgresql.org": 0.95, "sqlite.org": 0.95,
	"nginx.org": 0.9, "kernel.org": 0.95, "debian.org": 0.9, "ubuntu.com": 0.85,
	"microsoft.com": 0.85, "apple.com": 0.85, "google.com": 0.85,
	"nvidia.com": 0.85, "intel.com": 0.85, "ibm.com": 0.85,
	"reuters.com": 0.85, "apnews.com": 0.85, "bbc.com": 0.85, "bbc.co.uk": 0.85,
	"nytimes.com": 0.8, "theguardian.com": 0.8, "habr.com": 0.75, "habrahabr.ru": 0.75,
	"medium.com": 0.6, "dev.to": 0.65, "reddit.com": 0.55, "news.ycombinator.com": 0.6,
	"youtube.com": 0.6, "quora.com": 0.5,
}

var officialHints = []string{"docs", "doc", "documentation", "api", "official", "developer", "blog"}

// Quality assigns a lightweight domain-quality score in [0.3, 1.0].
// Unknown domains are neutral (0.6), never punished (§14).
func Quality(results []search.SearchResult) {
	for i := range results {
		host := strings.ToLower(hostOfURL(results[i].URL))
		score := 0.6
		if highQualityTLD.MatchString(host) {
			score = 0.95
		} else {
			for d, s := range knownGoodDomains {
				if host == d || strings.HasSuffix(host, "."+d) {
					score = s
					break
				}
			}
		}
		// §15: small official-source bonus via path hints.
		lower := strings.ToLower(results[i].URL)
		for _, h := range officialHints {
			if strings.Contains(lower, "/"+h) {
				score = math.Min(score+0.05, 1.0)
				break
			}
		}
		results[i].QualityScore = score
	}
}

// --- Freshness (§16) ---

// ASCII alternatives use \b word boundaries. Cyrillic stems are matched
// as plain substrings: RE2 \b is ASCII-only, so \bновост\b can never
// match (bug found in review — Russian fresh queries were not detected).
var freshQueryRe = regexp.MustCompile(
	`(?i)\b(news|latest|new|today|yesterday|this week|this month|now|current|recent|release|releases|2024|2025|2026)\b` +
		`|новост|сегодня|сейчас|последн|свеж|обновл|актуальн`)

// FreshnessSensitive reports whether a query needs fresh results.
func FreshnessSensitive(query string) bool { return freshQueryRe.MatchString(query) }

// Freshness scores results by age. Unknown dates are neutral 0.5
// (never treated as old, §16).
func Freshness(results []search.SearchResult, query string) {
	sensitive := FreshnessSensitive(query)
	for i := range results {
		pub := results[i].PublishedAt
		if pub == nil || pub.IsZero() {
			results[i].FreshnessScore = 0.5
			continue
		}
		ageDays := time.Since(*pub).Hours() / 24
		var s float64
		switch {
		case ageDays <= 2:
			s = 1.0
		case ageDays <= 7:
			s = 0.9
		case ageDays <= 30:
			s = 0.75
		case ageDays <= 90:
			s = 0.6
		case ageDays <= 365:
			s = 0.45
		default:
			s = 0.3
		}
		if !sensitive {
			// Evergreen query: compress the spread around neutral.
			s = 0.5 + (s-0.5)*0.4
		}
		results[i].FreshnessScore = s
	}
}

// --- Final score (§18) ---

// Score computes the weighted final score for each result.
func Score(results []search.SearchResult, w Weights) {
	for i := range results {
		results[i].FinalScore = w.RRF*results[i].RRFScore +
			w.Agreement*results[i].AgreementScore +
			w.Quality*results[i].QualityScore +
			w.Freshness*results[i].FreshnessScore
	}
}

// Rank runs the full scoring pipeline and returns results sorted by
// final score, then applies the MMR-style diversity selection and
// returns the top n (§17, §18).
func Rank(results []search.SearchResult, w Weights, enabledSources, n int) []search.SearchResult {
	Score(results, w)
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].FinalScore > results[j].FinalScore
	})
	return DiversitySelect(results, w, n)
}

// DiversitySelect is an MMR-style pass: walking results in score
// order, each time a domain is selected again its effective score is
// penalized; a candidate must still beat remaining unpenalized
// candidates to take the next slot (§17).
func DiversitySelect(sorted []search.SearchResult, w Weights, n int) []search.SearchResult {
	type domainState struct {
		count   int
		penalty float64
	}
	domains := map[string]*domainState{}
	out := make([]search.SearchResult, 0, n)
	used := make([]bool, len(sorted))

	for len(out) < n {
		best := -1
		bestScore := math.Inf(-1)
		for i, r := range sorted {
			if used[i] {
				continue
			}
			d := r.Domain
			if d == "" {
				d = hostOfURL(r.URL)
			}
			st := domains[d]
			eff := r.FinalScore
			if st != nil {
				eff -= st.penalty
			}
			if eff > bestScore {
				bestScore = eff
				best = i
			}
		}
		if best < 0 {
			break
		}
		used[best] = true
		r := sorted[best]
		d := r.Domain
		if d == "" {
			d = hostOfURL(r.URL)
		}
		st := domains[d]
		if st == nil {
			st = &domainState{}
			domains[d] = st
		}
		st.count++
		if st.count >= w.DiversityCap {
			st.penalty = math.Inf(1) // hard cap: same domain cannot dominate
		} else {
			st.penalty += w.DiversityP
		}
		out = append(out, r)
	}
	return out
}

// --- helpers ---

func hostOfURL(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.ToLower(s)
	if i := strings.LastIndex(s, ":"); i > strings.LastIndex(s, "]") {
		s = s[:i]
	}
	return strings.TrimPrefix(s, "www.")
}
