package config

import (
	"bufio"
	"net"
	"os"
	"strconv"
	"strings"
)

// Config holds all application settings. Every value can come from an
// environment variable; zero-config defaults keep the app usable with an
// empty .env file.
type Config struct {
	Host        string
	Port        string
	CacheDir    string
	DebugScores bool
	SearchDebug bool

	// HTTP client behavior
	SearchTimeoutSec int
	FetchTimeoutSec  int
	MaxRedirects     int
	MaxResponseBytes int64

	// Search
	ResultsPerSource int
	MaxQueryLength   int
	SourceWeights    map[string]float64
	Sources          SearchSources // per-source config (sources.go)

	// Managed browser (Yandex/Google/Startpage routes)
	BrowserEnabled    bool
	BrowserHeadless   bool
	BrowserDir        string
	BrowserTimeoutSec int
	BrowserProxy      string
	BrowserCDP        string
	GoogleEnabled     bool

	// Ranking weights
	RankRRFWeight       float64
	RankAgreementWeight float64
	RankQualityWeight   float64
	RankFreshnessWeight float64
	DiversityPenalty    float64
	DiversityPenaltyCap int

	// Selection / fetching
	FetchTopN        int
	MaxConcFetches   int
	MaxSourceChars   int
	MaxTotalLLMChars int

	// LLM
	LLMEnabled  bool
	LLMBaseURL  string
	LLMAPIKey   string
	LLMModel    string
	LLMMaxToken int
	LLMTimeoutS int

	// Cache TTLs (seconds)
	SearchCacheTTL int
	PageCacheTTL   int
	LLMCacheTTL    int
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envF64(key string, def float64) float64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// loadDotEnv applies KEY=VALUE pairs from .env to the process
// environment WITHOUT overriding variables that are already set. A
// missing file is not an error (zero-config requirement, task.md §4).
func loadDotEnv() {
	f, err := os.Open(".env")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		if k == "" {
			continue
		}
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
}

// Load builds a Config from the environment, applying defaults. Values
// from a local .env file are applied first (real environment wins).
func Load() *Config {
	loadDotEnv()
	c := &Config{
		Host:       env("HOST", "127.0.0.1"),
		Port:       env("PORT", "8080"),
		CacheDir:   env("CACHE_DIR", "cache"),
		DebugScores: envBool("DEBUG_SCORES", false),
		SearchDebug: envBool("SEARCH_DEBUG", false),

		SearchTimeoutSec: envInt("SEARCH_TIMEOUT", 25),
		FetchTimeoutSec:  envInt("FETCH_TIMEOUT", 10),
		MaxRedirects:     envInt("MAX_REDIRECTS", 5),
		MaxResponseBytes: int64(envInt("MAX_RESPONSE_KB", 2048)) * 1024,

		ResultsPerSource: envInt("RESULTS_PER_SOURCE", 15),
		MaxQueryLength:   envInt("MAX_QUERY_LENGTH", 500),
		SourceWeights: map[string]float64{
			"duckduckgo": envF64("WEIGHT_DUCKDUCKGO", 1.0),
			"brave":      envF64("WEIGHT_BRAVE", 1.0),
			"mojeek":     envF64("WEIGHT_MOJEEK", 1.0),
			"wikipedia":  envF64("WEIGHT_WIKIPEDIA", 1.0),
			"google":     envF64("WEIGHT_GOOGLE", 1.0),
			"searxng":    envF64("WEIGHT_SEARXNG", 1.0),
		},
		Sources: DefaultSearchSources(env),

		BrowserEnabled:    envBool("BROWSER_ENABLE", true),
		// Headed by default: headless Chromium gets captcha-walled by
		// Google/Yandex immediately, a visible window passes as the user.
		BrowserHeadless:   envBool("BROWSER_HEADLESS", false),
		BrowserDir:        env("BROWSER_DIR", "browser"),
		BrowserTimeoutSec: envInt("BROWSER_TIMEOUT_SEC", 30),
		BrowserProxy:      env("BROWSER_PROXY", ""),
		BrowserCDP:        env("BROWSER_CDP", ""),
		GoogleEnabled:     envBool("SRC_GOOGLE_ENABLE", true),

		RankRRFWeight:       envF64("RANK_RRF_WEIGHT", 0.50),
		RankAgreementWeight: envF64("RANK_AGREEMENT_WEIGHT", 0.30),
		RankQualityWeight:   envF64("RANK_QUALITY_WEIGHT", 0.15),
		RankFreshnessWeight: envF64("RANK_FRESHNESS_WEIGHT", 0.05),
		DiversityPenalty:    envF64("DIVERSITY_PENALTY", 0.15),
		DiversityPenaltyCap: envInt("DIVERSITY_PENALTY_CAP", 3),

		FetchTopN:        envInt("FETCH_TOP_N", 8),
		MaxConcFetches:   envInt("MAX_CONCURRENT_FETCHES", 4),
		MaxSourceChars:   envInt("MAX_SOURCE_CHARS", 8000),
		MaxTotalLLMChars: envInt("MAX_TOTAL_LLM_CHARS", 45000),

		LLMEnabled:  envBool("LLM_ENABLED", true),
		LLMBaseURL:  strings.TrimRight(env("LLM_BASE_URL", ""), "/"),
		LLMAPIKey:   env("LLM_API_KEY", ""),
		LLMModel:    env("LLM_MODEL", ""),
		LLMMaxToken: envInt("LLM_MAX_TOKENS", 1500),
		LLMTimeoutS: envInt("LLM_TIMEOUT", 60),

		SearchCacheTTL: envInt("SEARCH_CACHE_TTL", 3600),
		PageCacheTTL:   envInt("PAGE_CACHE_TTL", 21600),
		LLMCacheTTL:    envInt("LLM_CACHE_TTL", 3600),
	}

	// A missing key or model means the AI stage is disabled entirely;
	// search keeps working (task.md §25, §29).
	if c.LLMAPIKey == "" || c.LLMModel == "" || c.LLMBaseURL == "" {
		c.LLMEnabled = false
	}
	return c
}



// Addr returns the bind address. The default HOST is 127.0.0.1
// (local-only, §46); HOST=0.0.0.0 opens the app to the local network.
func (c *Config) Addr() string { return net.JoinHostPort(c.Host, c.Port) }
