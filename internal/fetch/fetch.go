// fetch.go downloads pages concurrently with SSRF protection, strict
// timeouts, size limits, per-domain rate limiting and a concurrency
// semaphore (§21, §22, §46). Extracted text and publication dates are
// cached on the filesystem (§38, §39).
package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/FrantFranty/iris/internal/httpx"
	"github.com/FrantFranty/iris/internal/normalize"
	"github.com/FrantFranty/iris/internal/search"
)

// Fetched pairs a result with its extracted content.
type Fetched struct {
	Result      search.SearchResult
	Content     string
	PublishedAt *time.Time
	Err         error
}

// PageCache stores fetched page text (§38); *cache.Cache satisfies it.
type PageCache interface {
	Get(namespace, rawKey string, ttl time.Duration) ([]byte, bool)
	Set(namespace, rawKey string, value any)
}

// Options controls the fetch stage.
type Options struct {
	Timeout       time.Duration
	MaxBytes      int64
	MaxConcurrent int
	MaxChars      int // extracted text truncation per page
	UserAgent     string

	Cache   PageCache     // optional filesystem page cache (§38)
	PageTTL time.Duration // PAGE_CACHE_TTL (§39)
}

// cachedPage is the JSON shape stored in cache/pages.
type cachedPage struct {
	Text        string     `json:"text"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
}

// Fetcher downloads and extracts pages, caching results per URL.
type Fetcher struct {
	opts    Options
	limiter *rate.Limiter // global rate
	perHost map[string]*rate.Limiter
	mu      sync.Mutex
}

// NewFetcher builds a fetcher with sane limits.
func NewFetcher(opts Options) *Fetcher {
	if opts.MaxConcurrent <= 0 {
		opts.MaxConcurrent = 4
	}
	return &Fetcher{
		opts:    opts,
		limiter: rate.NewLimiter(rate.Limit(8), 8), // global: 8 req/s burst
		perHost: map[string]*rate.Limiter{},
	}
}

func (f *Fetcher) hostLimiter(host string) *rate.Limiter {
	f.mu.Lock()
	defer f.mu.Unlock()
	if l, ok := f.perHost[host]; ok {
		return l
	}
	l := rate.NewLimiter(rate.Limit(1), 1) // 1 req/s per host
	f.perHost[host] = l
	return l
}

// FetchAll fetches the given results concurrently (bounded by a
// semaphore), honoring per-domain rate limits. Results keep input
// order. Failures yield Fetched with Err set — the caller filters.
func (f *Fetcher) FetchAll(ctx context.Context, results []search.SearchResult) []Fetched {
	out := make([]Fetched, len(results))
	sem := make(chan struct{}, f.opts.MaxConcurrent)
	var wg sync.WaitGroup
	for i, r := range results {
		wg.Add(1)
		go func(i int, r search.SearchResult) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			host := hostOf(r.URL)
			_ = f.limiter.Wait(ctx)
			_ = f.hostLimiter(host).Wait(ctx)

			content, date, err := f.fetchOne(ctx, r.URL)
			out[i] = Fetched{Result: r, Content: content, PublishedAt: date, Err: err}
		}(i, r)
	}
	wg.Wait()
	return out
}

func (f *Fetcher) fetchOne(ctx context.Context, pageURL string) (string, *time.Time, error) {
	if err := httpx.CheckURL(pageURL); err != nil {
		return "", nil, err
	}

	// Page cache (§38): key = normalized URL, TTL = PAGE_CACHE_TTL.
	key := normalize.URL(pageURL)
	if f.opts.Cache != nil {
		if data, ok := f.opts.Cache.Get("pages", key, f.opts.PageTTL); ok {
			var cp cachedPage
			if json.Unmarshal(data, &cp) == nil && len(cp.Text) >= 200 {
				return cp.Text, cp.PublishedAt, nil
			}
		}
	}

	_, body, err := httpx.Get(ctx, pageURL, f.opts.Timeout, f.opts.MaxBytes)
	if err != nil {
		return "", nil, err
	}
	_, text, date := Extract(string(body))
	if len(text) > f.opts.MaxChars {
		text = normalize.Truncate(text, f.opts.MaxChars) // rune-safe cut (review fix)
	}
	if len(text) < 200 {
		return "", nil, fmt.Errorf("too little content extracted (%d chars)", len(text))
	}
	if f.opts.Cache != nil {
		f.opts.Cache.Set("pages", key, cachedPage{Text: text, PublishedAt: date})
	}
	return text, date, nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Hostname()
}
