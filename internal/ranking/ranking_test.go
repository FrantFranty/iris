package ranking

import (
	"testing"
	"time"

	"github.com/FrantFranty/iris/internal/search"
)

func mkResults() []search.SearchResult {
	return []search.SearchResult{
		{URL: "https://a.com/1", Title: "A", Source: "duckduckgo", Position: 1, SourceCount: 4, Domain: "a.com"},
		{URL: "https://b.com/1", Title: "B", Source: "brave", Position: 1, SourceCount: 1, Domain: "b.com"},
		{URL: "https://c.com/1", Title: "C", Source: "mojeek", Position: 5, SourceCount: 2, Domain: "c.com"},
		{URL: "https://d.com/1", Title: "D", Source: "wikipedia", Position: 2, SourceCount: 1, Domain: "d.com"},
	}
}

func TestRRFAggregation(t *testing.T) {
	rs := []search.SearchResult{
		{URL: "https://x.com/", Source: "duckduckgo", Position: 1},
		{URL: "https://x.com/", Source: "brave", Position: 1},
		{URL: "https://y.com/", Source: "duckduckgo", Position: 9},
	}
	RRF(rs, nil)
	AggregateRRF(rs)
	// x.com appeared rank 1 twice → 2/(60+1); y.com 1/(60+10).
	if rs[0].RRFScore <= rs[2].RRFScore {
		t.Errorf("expected x.com RRF %v > y.com %v", rs[0].RRFScore, rs[2].RRFScore)
	}
	// Normalized: x must be 1.0.
	if rs[0].RRFScore < 0.999 {
		t.Errorf("expected normalized top RRF ~1.0, got %v", rs[0].RRFScore)
	}
}

func TestAgreement(t *testing.T) {
	rs := mkResults()
	Agreement(rs, 4)
	if rs[0].AgreementScore != 1.0 {
		t.Errorf("agreement for 4/4 = %v, want 1.0", rs[0].AgreementScore)
	}
	if rs[1].AgreementScore != 0.25 {
		t.Errorf("agreement for 1/4 = %v, want 0.25", rs[1].AgreementScore)
	}
}

func TestQualityNeutralForUnknown(t *testing.T) {
	rs := []search.SearchResult{{URL: "https://unknown-small-site.net/page"}}
	Quality(rs)
	if rs[0].QualityScore != 0.6 {
		t.Errorf("unknown domain quality = %v, want neutral 0.6", rs[0].QualityScore)
	}
	rs2 := []search.SearchResult{{URL: "https://docs.python.org/3/tutorial/"}}
	Quality(rs2)
	if rs2[0].QualityScore <= 0.6 {
		t.Errorf("python docs quality = %v, want > 0.6", rs2[0].QualityScore)
	}
}

func TestFreshnessUnknownDateNeutral(t *testing.T) {
	rs := []search.SearchResult{{URL: "https://a.com/"}}
	Freshness(rs, "latest AI news")
	if rs[0].FreshnessScore != 0.5 {
		t.Errorf("unknown date freshness = %v, want neutral 0.5", rs[0].FreshnessScore)
	}
}

func TestFreshnessSensitive(t *testing.T) {
	if !FreshnessSensitive("latest NVIDIA news") {
		t.Error("news query should be freshness-sensitive")
	}
	if FreshnessSensitive("what is TCP") {
		t.Error("evergreen query should not be freshness-sensitive")
	}
	old := time.Now().AddDate(-2, 0, 0)
	rs := []search.SearchResult{{URL: "https://a.com/", PublishedAt: &old}}
	Freshness(rs, "latest AI news")
	if rs[0].FreshnessScore >= 0.5 {
		t.Errorf("2-year-old page on news query = %v, want < 0.5", rs[0].FreshnessScore)
	}
}

func TestDiversitySelect(t *testing.T) {
	mk := func(i int) search.SearchResult {
		return search.SearchResult{
			URL: "https://dom" + itoa(i) + ".com/p" + itoa(i), Domain: "dom" + itoa(i) + ".com",
			FinalScore: float64(100-i) / 100,
		}
	}
	// One dominant domain plus a close competitor: the penalty (0.15)
	// must interleave y.com into the top 3.
	in := []search.SearchResult{
		{URL: "https://x.com/1", Domain: "x.com", FinalScore: 1.0},
		{URL: "https://x.com/2", Domain: "x.com", FinalScore: 0.95},
		{URL: "https://x.com/3", Domain: "x.com", FinalScore: 0.90},
		{URL: "https://x.com/4", Domain: "x.com", FinalScore: 0.85},
		{URL: "https://y.com/1", Domain: "y.com", FinalScore: 0.75},
	}
	out := DiversitySelect(in, DefaultWeights(), 3)
	// x.com must not take all three slots: y.com should appear.
	foundY := false
	for _, r := range out {
		if r.Domain == "y.com" {
			foundY = true
		}
	}
	if !foundY {
		t.Errorf("diversity failed: %v", out)
	}
	_ = mk
}

func TestRankOrdersByFinalScore(t *testing.T) {
	rs := mkResults()
	RRF(rs, nil)
	AggregateRRF(rs)
	Agreement(rs, 4)
	Quality(rs)
	Freshness(rs, "what is TCP")
	top := Rank(rs, DefaultWeights(), 4, 3)
	if len(top) != 3 {
		t.Fatalf("want top 3, got %d", len(top))
	}
	for i := 1; i < len(top); i++ {
		if top[i].FinalScore > top[i-1].FinalScore && top[i].Domain == top[i-1].Domain {
			t.Error("ranking not monotonic within same domain")
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
