// sources.go — dedicated per-source configuration for the search
// stage. Each engine can be enabled/disabled, re-weighted and given a
// custom endpoint without touching code: all of it lives in .env under
// the SRC_* prefix (zero-config defaults keep everything keyless).
package config

import "strings"

// SourceCfg is the tunable configuration of one search source.
type SourceCfg struct {
	Enabled bool
	Weight  float64
	// Endpoint is the base URL the scraper hits. Override for
	// self-hosted instances (SearXNG) or mirrors.
	Endpoint string
	// APIKey is only used by sources that accept an optional key
	// (Marginalia: "public" by default).
	APIKey string
}

// SearchSources holds the per-source settings for the search stage.
type SearchSources struct {
	DuckDuckGo SourceCfg
	Brave      SourceCfg
	Mojeek     SourceCfg
	Bing       SourceCfg
	Yandex     SourceCfg
	Wikipedia  SourceCfg
	WikipediaRU SourceCfg
	Marginalia SourceCfg
	Startpage  SourceCfg
	Ecosia     SourceCfg
	SearXNG    SourceCfg
	Google     SourceCfg
	SearXPub   SourceCfg
}

// Enabled returns the enabled ones, keyed by engine name (the
// same names the engine/status chips/weights use).
func (s SearchSources) Enabled() map[string]bool {
	return map[string]bool{
		"duckduckgo":   s.DuckDuckGo.Enabled,
		"brave":        s.Brave.Enabled,
		"mojeek":       s.Mojeek.Enabled,
		"bing":         s.Bing.Enabled,
		"yandex":       s.Yandex.Enabled,
		"wikipedia":    s.Wikipedia.Enabled,
		"wikipedia_ru": s.WikipediaRU.Enabled,
		"marginalia":   s.Marginalia.Enabled,
		"startpage":    s.Startpage.Enabled,
		"ecosia":       s.Ecosia.Enabled,
		"searxng":      s.SearXNG.Enabled,
		"google":       s.Google.Enabled,
		"searx_public": s.SearXPub.Enabled,
	}
}

// Weights returns an RRF weight map keyed by engine name; disabled
// sources still contribute their configured weight so re-enabling does
// not silently change relative weighting.
func (s SearchSources) Weights() map[string]float64 {
	return map[string]float64{
		"duckduckgo":   s.DuckDuckGo.Weight,
		"brave":        s.Brave.Weight,
		"mojeek":       s.Mojeek.Weight,
		"bing":         s.Bing.Weight,
		"yandex":       s.Yandex.Weight,
		"wikipedia":    s.Wikipedia.Weight,
		"wikipedia_ru": s.WikipediaRU.Weight,
		"marginalia":   s.Marginalia.Weight,
		"startpage":    s.Startpage.Weight,
		"ecosia":       s.Ecosia.Weight,
		"searxng":      s.SearXNG.Weight,
		"google":       s.Google.Weight,
		"searx_public": s.SearXPub.Weight,
	}
}

// DefaultSearchSources builds the zero-config source set: every keyless
// source is on, API-keyed ones are off unless a key/URL is provided.
func DefaultSearchSources(env func(string, string) string) SearchSources {
	googleKey := strings.TrimSpace(env("GOOGLE_URL_SEARCH_KEY", "")) // legacy, ignored
	_ = googleKey

	searxURL := strings.TrimSpace(env("SEARXNG_URL", ""))
	_ = searxURL // consumed above via Enabled/Endpoint wiring
	margKey := strings.TrimSpace(env("MARGINALIA_API_KEY", ""))
	if margKey == "" {
		margKey = "public" // free shared key documented by Marginalia
	}

	return SearchSources{
		DuckDuckGo: SourceCfg{
			Enabled:  envBool("SRC_DUCKDUCKGO_ENABLE", true),
			Weight:   envF64("SRC_DUCKDUCKGO_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_DUCKDUCKGO_ENDPOINT", "https://lite.duckduckgo.com"), "/"),
		},
		Brave: SourceCfg{
			Enabled:  envBool("SRC_BRAVE_ENABLE", true),
			Weight:   envF64("SRC_BRAVE_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_BRAVE_ENDPOINT", "https://search.brave.com"), "/"),
		},
		Mojeek: SourceCfg{
			Enabled:  envBool("SRC_MOJEEK_ENABLE", true),
			Weight:   envF64("SRC_MOJEEK_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_MOJEEK_ENDPOINT", "https://www.mojeek.com"), "/"),
		},
		Bing: SourceCfg{
			Enabled:  envBool("SRC_BING_ENABLE", true),
			Weight:   envF64("SRC_BING_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_BING_ENDPOINT", "https://www.bing.com"), "/"),
		},
		Yandex: SourceCfg{
			// On by default (user request); from datacenter IPs Yandex
			// often captcha-walls non-browser clients and the source
			// then reports an honest error status.
			Enabled:  envBool("SRC_YANDEX_ENABLE", true),
			Weight:   envF64("SRC_YANDEX_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_YANDEX_ENDPOINT", "https://yandex.com"), "/"),
		},
		Wikipedia: SourceCfg{
			Enabled:  envBool("SRC_WIKIPEDIA_ENABLE", true),
			Weight:   envF64("SRC_WIKIPEDIA_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_WIKIPEDIA_ENDPOINT", "https://en.wikipedia.org"), "/"),
		},
		WikipediaRU: SourceCfg{
			// Russian Wikipedia: independent API source, zero cost.
			Enabled:  envBool("SRC_WIKIPEDIA_RU_ENABLE", true),
			Weight:   envF64("SRC_WIKIPEDIA_RU_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_WIKIPEDIA_RU_ENDPOINT", "https://ru.wikipedia.org"), "/"),
		},
		Marginalia: SourceCfg{
			Enabled:  envBool("SRC_MARGINALIA_ENABLE", true),
			Weight:   envF64("SRC_MARGINALIA_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_MARGINALIA_ENDPOINT", "https://api2.marginalia-search.com"), "/"),
			APIKey:   margKey,
		},
		Startpage: SourceCfg{
			Enabled:  envBool("SRC_STARTPAGE_ENABLE", true),
			Weight:   envF64("SRC_STARTPAGE_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_STARTPAGE_ENDPOINT", "https://www.startpage.com"), "/"),
		},
		Ecosia: SourceCfg{
			Enabled:  envBool("SRC_ECOSIA_ENABLE", true),
			Weight:   envF64("SRC_ECOSIA_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_ECOSIA_ENDPOINT", "https://www.ecosia.org"), "/"),
		},
		SearXNG: SourceCfg{
			// Optional self-hosted aggregator; off unless a URL is set.
			Enabled:  envBool("SRC_SEARXNG_ENABLE", false) && searxURL != "",
			Weight:   envF64("SRC_SEARXNG_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(searxURL, "/"),
		},
		Google: SourceCfg{
			// Needs the managed browser (JS-only SERP); off when the
			// browser subsystem is disabled.
			Enabled:  envBool("SRC_GOOGLE_ENABLE", true) && envBool("BROWSER_ENABLE", true),
			Weight:   envF64("SRC_GOOGLE_WEIGHT", 1.0),
			Endpoint: strings.TrimRight(env("SRC_GOOGLE_ENDPOINT", "https://www.google.com"), "/"),
		},
		SearXPub: SourceCfg{
			// Public SearXNG instances with JSON enabled; comma-separated
			// list, empty = defaults used. Off by default because public
			// instances are rate-limited and flaky.
			Enabled: envBool("SRC_SEARX_PUBLIC_ENABLE", false),
			Weight:  envF64("SRC_SEARX_PUBLIC_WEIGHT", 0.8),
		},
	}
}
