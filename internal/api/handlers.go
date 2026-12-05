// api/handlers.go wires the pipeline: /api/health, /api/search (fast,
// ranked results) and /api/ai (report stage reusing cached search).
package api

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/FrantFranty/iris/internal/browser"
	"github.com/FrantFranty/iris/internal/cache"
	"github.com/FrantFranty/iris/internal/config"
	"github.com/FrantFranty/iris/internal/dedupe"
	"github.com/FrantFranty/iris/internal/fetch"
	"github.com/FrantFranty/iris/internal/llm"
	"github.com/FrantFranty/iris/internal/normalize"
	"github.com/FrantFranty/iris/internal/ranking"
	"github.com/FrantFranty/iris/internal/search"
)

// Server holds shared dependencies for handlers.
type Server struct {
	cfg     *config.Config
	engine  *search.Engine
	fetcher *fetch.Fetcher
	cache   *cache.Cache
	llm     *llm.Client
	flight  singleflight.Group // dedupes concurrent identical searches
	enabled int                // number of enabled sources (for agreement normalization)
	hasAI   bool               // LLM configured — the UI hides its panel when false
}

// New builds the Server with all sources configured per §4-§5.
func New(cfg *config.Config, c *cache.Cache) *Server {
	search.SetSearchDebug(cfg.SearchDebug)
	srcs := cfg.Sources

	// Shared managed browser: system Chrome/Edge when present, else a
	// rod-downloaded Chromium. Used by Google/Yandex/Startpage whose
	// bot checks only pass in a real browser environment.
	var bm *browser.Manager
	if cfg.BrowserEnabled {
		bm = browser.New(browser.Config{
			Enabled:  true,
			Headless: cfg.BrowserHeadless,
			Dir:      cfg.BrowserDir,
			Timeout:  time.Duration(cfg.BrowserTimeoutSec) * time.Second,
			PoolSize: 3,
			Proxy:    cfg.BrowserProxy,
			CDP:      cfg.BrowserCDP,
		})
		// Perf: launch the process now, not on the first user search.
		bm.Warmup()
	}

	sources := []search.Source{
		search.DuckDuckGo{Endpoint: srcs.DuckDuckGo.Endpoint},
		search.Brave{Endpoint: srcs.Brave.Endpoint},
		search.Mojeek{Endpoint: srcs.Mojeek.Endpoint},
		search.Bing{Endpoint: srcs.Bing.Endpoint},
		search.Yandex{Endpoint: srcs.Yandex.Endpoint, Browser: bm},
		search.Wikipedia{Endpoint: srcs.Wikipedia.Endpoint},
		search.WikipediaRU{Endpoint: srcs.WikipediaRU.Endpoint},
		search.Marginalia{Endpoint: srcs.Marginalia.Endpoint, APIKey: srcs.Marginalia.APIKey},
		search.Startpage{Endpoint: srcs.Startpage.Endpoint, Browser: bm},
		search.Ecosia{Endpoint: srcs.Ecosia.Endpoint},
		search.SearXNG{BaseURL: srcs.SearXNG.Endpoint},
		search.Google{Browser: bm},
	}
	if srcs.SearXPub.Enabled {
		instances := search.PublicSearXNGDefaults
		if list := strings.TrimSpace(lookupEnv("SEARXNG_PUBLIC")); list != "" {
			instances = strings.Split(list, ",")
			for i := range instances {
				instances[i] = strings.TrimSpace(instances[i])
			}
		}
		sources = append(sources, search.SearXPub{Instances: instances})
	}
	eng := search.NewEngine(
		time.Duration(cfg.SearchTimeoutSec)*time.Second,
		srcs.Weights(),
		sources...,
	)
	for name, on := range srcs.Enabled() {
		if !on {
			eng.Disable(name)
		}
	}

	s := &Server{
		cfg:    cfg,
		engine: eng,
		fetcher: fetch.NewFetcher(fetch.Options{
			Timeout:       time.Duration(cfg.FetchTimeoutSec) * time.Second,
			MaxBytes:      cfg.MaxResponseBytes,
			MaxConcurrent: cfg.MaxConcFetches,
			MaxChars:      cfg.MaxSourceChars,
			Cache:         c,
			PageTTL:       time.Duration(cfg.PageCacheTTL) * time.Second,
		}),
		cache:   c,
		enabled: 0,
	}
	for name, on := range eng.SourceStates() {
		if on {
			s.enabled++
		}
		_ = name
	}
	// AI is "present" only when a model is actually configured (key +
	// base URL + model). Exposed via /api/health so the UI never runs
	// its thinking animation for a summary that can never arrive.
	s.hasAI = cfg.LLMEnabled && cfg.LLMAPIKey != "" && cfg.LLMBaseURL != "" && cfg.LLMModel != ""
	if s.hasAI {
		s.llm = llm.New(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, cfg.LLMMaxToken,
			time.Duration(cfg.LLMTimeoutS)*time.Second)
	}
	return s
}

func lookupEnv(k string) string {
	v, _ := os.LookupEnv(k)
	return v
}

func envOr(k string) string {
	if v := strings.TrimSpace(lookupEnv(k)); v != "" {
		return v
	}
	return ""
}

// Routes returns the handler with all routes registered.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("GET /api/ai", s.handleAI)
	return logMiddleware(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "ai": s.hasAI})
}

// --- /api/search ---

type searchResponse struct {
	Query   string                `json:"query"`
	Results []resultJSON          `json:"results"`
	Sources []search.SourceStatus `json:"sources"`
	Timing  map[string]int64      `json:"timing"`
}

type resultJSON struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Domain     string   `json:"domain"`
	Snippet    string   `json:"snippet,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	FinalScore float64  `json:"score,omitempty"`
}

// searchRun carries one flight-shared multi-engine search result.
type searchRun struct {
	raw      []search.SearchResult
	statuses []search.SourceStatus
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	query, ok := validateQuery(w, r, s.cfg.MaxQueryLength)
	if !ok {
		return
	}
	limit := clampLimit(r)

	// Cache (§38): key = query + limit. A nil cache (dir failed to
	// create) just disables caching.
	ck := query + "|" + strconv.Itoa(limit)
	if s.cache != nil {
		if data, ok := s.cache.Get("search", ck, time.Duration(s.cfg.SearchCacheTTL)*time.Second); ok {
			var cached searchResponse
			if json.Unmarshal(data, &cached) == nil && len(cached.Results) > 0 {
				cached.Timing = map[string]int64{"search_ms": 0, "cached": 1}
				writeJSON(w, http.StatusOK, cached)
				return
			}
		}
	}

	// 1. Parallel multi-engine search (§42). Concurrent identical
	// queries (double-click, AI re-run, multiple tabs) share ONE flight
	// instead of hammering sources twice (perf: singleflight).
	v, err, _ := s.flight.Do(ck, func() (any, error) {
		raw, statuses := s.engine.Run(r.Context(), query, s.cfg.ResultsPerSource)
		return searchRun{raw: raw, statuses: statuses}, nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	run := v.(searchRun)
	raw, statuses := run.raw, run.statuses
	searchMS := time.Since(start).Milliseconds()

	// 2. RRF per raw source-local lists first (§11): every engine votes
	// with its own rank BEFORE merging, so votes from all engines are
	// preserved when duplicates are merged by dedupe.
	ranking.RRF(raw, s.engine.Weights())

	// 3. Normalize domains, drop non-http(s) schemes, dedupe (§8, §9).
	kept := raw[:0]
	for i := range raw {
		if !strings.HasPrefix(raw[i].URL, "http://") && !strings.HasPrefix(raw[i].URL, "https://") {
			continue // drop javascript:/data:/unknown schemes (review fix)
		}
		raw[i].Domain = normalize.Domain(raw[i].URL)
		kept = append(kept, raw[i])
	}
	merged := dedupe.Merge(kept)

	// 4. Aggregate RRF votes from merged duplicates, then the rest of
	// scoring: agreement → quality → freshness (§13-§16).
	ranking.AggregateRRF(merged)
	ranking.Agreement(merged, max(1, s.enabled))
	ranking.Quality(merged)
	ranking.Freshness(merged, query)

	// 5. Rank + MMR diversity selection, take top N (§44).
	top := ranking.Rank(merged, ranking.Weights{
		RRF: s.cfg.RankRRFWeight, Agreement: s.cfg.RankAgreementWeight,
		Quality: s.cfg.RankQualityWeight, Freshness: s.cfg.RankFreshnessWeight,
		DiversityP: s.cfg.DiversityPenalty, DiversityCap: s.cfg.DiversityPenaltyCap,
	}, s.enabled, limit)

	resp := searchResponse{
		Query:   query,
		Results: toResultJSON(top, s.cfg.DebugScores),
		Sources: statuses,
		Timing:  map[string]int64{"search_ms": searchMS},
	}
	if s.cache != nil {
		s.cache.Set("search", ck, resp)
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- /api/ai ---

type aiResponse struct {
	Query      string           `json:"query"`
	Report     *llm.Report      `json:"report,omitempty"`
	Text       string           `json:"text,omitempty"` // plain-text fallback
	Error      string           `json:"error,omitempty"`
	SourceRefs []sourceRef      `json:"source_refs"`
	Timing     map[string]int64 `json:"timing"`
}

type sourceRef struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Domain string `json:"domain"`
}

func (s *Server) handleAI(w http.ResponseWriter, r *http.Request) {
	query, ok := validateQuery(w, r, s.cfg.MaxQueryLength)
	if !ok {
		return
	}

	resp := aiResponse{Query: query, SourceRefs: []sourceRef{}}

	// AI disabled entirely (no key/model) → graceful degradation (§29).
	if s.llm == nil {
		resp.Error = "ai_disabled"
		resp.Text = "AI summary unavailable: no LLM configured. Search works without it."
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// LLM cache (§38).
	if s.cache != nil {
		if data, ok := s.cache.Get("llm", query, time.Duration(s.cfg.LLMCacheTTL)*time.Second); ok {
			var cached aiResponse
			if json.Unmarshal(data, &cached) == nil {
				cached.Timing = map[string]int64{"llm_ms": 0, "cached": 1}
				writeJSON(w, http.StatusOK, cached)
				return
			}
		}
	}

	// Reuse cached search results for this query (same key as handleSearch).
	fetchStart := time.Now()
	var top []search.SearchResult
	ck := query + "|" + strconv.Itoa(s.cfg.FetchTopN+2)
	if s.cache != nil {
		if data, ok := s.cache.Get("search", ck, time.Duration(s.cfg.SearchCacheTTL)*time.Second); ok {
			var cached searchResponse
			if json.Unmarshal(data, &cached) == nil {
				top = make([]search.SearchResult, 0, len(cached.Results))
				for _, res := range cached.Results {
					top = append(top, search.SearchResult{
						ID: res.ID, Title: res.Title, URL: res.URL,
						Domain: res.Domain, Snippet: res.Snippet,
					})
				}
			}
		}
	}
	if top == nil {
	// Cache miss: run the search stage ourselves with a wider net.
	// Same pipeline as handleSearch: RRF before merge so no engine vote
	// is lost in dedupe.
	raw, _ := s.engine.Run(r.Context(), query, s.cfg.ResultsPerSource)
	ranking.RRF(raw, s.engine.Weights())
	kept := raw[:0]
	for i := range raw {
		if !strings.HasPrefix(raw[i].URL, "http://") && !strings.HasPrefix(raw[i].URL, "https://") {
			continue
		}
		raw[i].Domain = normalize.Domain(raw[i].URL)
		kept = append(kept, raw[i])
	}
	merged := dedupe.Merge(kept)
	ranking.AggregateRRF(merged)
		ranking.Agreement(merged, max(1, s.enabled))
		ranking.Quality(merged)
		ranking.Freshness(merged, query)
		top = ranking.Rank(merged, ranking.Weights{
			RRF: s.cfg.RankRRFWeight, Agreement: s.cfg.RankAgreementWeight,
			Quality: s.cfg.RankQualityWeight, Freshness: s.cfg.RankFreshnessWeight,
			DiversityP: s.cfg.DiversityPenalty, DiversityCap: s.cfg.DiversityPenaltyCap,
		}, s.enabled, s.cfg.FetchTopN+2)
	}

	// 7. Fetch top pages concurrently (§21) with SSRF protection (§22).
	fetched := s.fetcher.FetchAll(r.Context(), top[:min(len(top), s.cfg.FetchTopN)])
	fetchMS := time.Since(fetchStart).Milliseconds()

	// §16/§24: re-score freshness with dates extracted from page meta
	// tags, so freshness can use real publication dates when available.
	dates := make(map[string]*time.Time, len(fetched))
	for _, f := range fetched {
		if f.Err == nil && f.PublishedAt != nil {
			dates[normalize.URL(f.Result.URL)] = f.PublishedAt
		}
	}
	if len(dates) > 0 {
		for i := range top {
			if t, ok := dates[normalize.URL(top[i].URL)]; ok {
				top[i].PublishedAt = t
			}
		}
		ranking.Freshness(top, query)
	}

	// 6. Build LLM context (§24, §26, §45).
	var sources []llm.SourceInput
	var refs []sourceRef
	used := 0
	for i, f := range fetched {
		if f.Err != nil || f.Content == "" {
			continue
		}
		id := "S" + strconv.Itoa(i+1)
		refs = append(refs, sourceRef{ID: id, Title: f.Result.Title, URL: f.Result.URL, Domain: f.Result.Domain})
		chunk := f.Content
		if used+len(chunk) > s.cfg.MaxTotalLLMChars {
			rem := s.cfg.MaxTotalLLMChars - used
			if rem < 500 {
				break
			}
			chunk = normalize.Truncate(chunk, rem) // rune-safe cut (review fix)
		}
		used += len(chunk)
		sources = append(sources, llm.SourceInput{
			ID: id, Title: f.Result.Title, URL: f.Result.URL,
			Domain: f.Result.Domain, Content: chunk,
		})
	}

	if len(sources) == 0 {
		resp.Error = "no_content"
		resp.Text = "AI summary unavailable: could not fetch readable content for any top result."
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// 8. ONE LLM request (§25).
	llmStart := time.Now()
	raw, err := s.llm.Complete(r.Context(), llm.SystemPrompt,
		llm.BuildUserPrompt(query, sources, s.cfg.MaxTotalLLMChars))
	llmMS := time.Since(llmStart).Milliseconds()
	if err != nil {
		log.Printf("llm error: %v", err)
		resp.Error = "llm_error"
		resp.Text = "AI summary unavailable: model request failed."
		resp.Timing = map[string]int64{"fetch_ms": fetchMS, "llm_ms": llmMS}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// 9. Parse & validate (§28).
	report, fallback := llm.ParseReport(raw)
	resp.Timing = map[string]int64{"fetch_ms": fetchMS, "llm_ms": llmMS}
	if report != nil {
		filterReportCitations(report, refs)
		resp.Report = report
	} else {
		resp.Error = "parse_error"
		resp.Text = fallback
	}
	resp.SourceRefs = refs

	if s.cache != nil {
		s.cache.Set("llm", query, resp)
	}
	writeJSON(w, http.StatusOK, resp)
}

// filterReportCitations drops citations to source IDs that were not
// provided (§27 rule 9 enforcement on the output side).
func filterReportCitations(rep *llm.Report, refs []sourceRef) {
	valid := map[string]bool{}
	for _, ref := range refs {
		valid[ref.ID] = true
	}
	keep := func(srcs []string) []string {
		out := srcs[:0]
		for _, s := range srcs {
			if valid[s] {
				out = append(out, s)
			}
		}
		return out
	}
	for i := range rep.KeyPoints {
		rep.KeyPoints[i].Sources = keep(rep.KeyPoints[i].Sources)
	}
	for i := range rep.Conflicts {
		rep.Conflicts[i].Sources = keep(rep.Conflicts[i].Sources)
	}
	clean := rep.SourceIDs[:0]
	for _, id := range rep.SourceIDs {
		if valid[id] {
			clean = append(clean, id)
		}
	}
	rep.SourceIDs = clean
}

// --- helpers ---

func validateQuery(w http.ResponseWriter, r *http.Request, maxLen int) (string, bool) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing or empty query parameter 'q'"})
		return "", false
	}
	if len(q) > maxLen {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "query too long"})
		return "", false
	}
	return q, true
}

func clampLimit(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil {
		n = 10
	}
	if n < 3 {
		n = 3
	}
	if n > 20 {
		n = 20
	}
	return n
}

func toResultJSON(results []search.SearchResult, debug bool) []resultJSON {
	out := make([]resultJSON, 0, len(results))
	for i, r := range results {
		rj := resultJSON{
			ID: "S" + strconv.Itoa(i+1), Title: r.Title, URL: r.URL,
			Domain: r.Domain, Snippet: r.Snippet, Sources: r.Sources,
		}
		if debug {
			rj.FinalScore = r.FinalScore
		}
		out = append(out, rj)
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.String(), time.Since(start).Round(time.Millisecond))
	})
}
