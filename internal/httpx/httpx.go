// Package httpx provides shared HTTP client helpers for all outbound
// requests: a single reusable client (connection reuse), SSRF-safe
// redirect validation, and size-limited body reads.
package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// ErrBlocked is returned when a URL is rejected by SSRF protection.
var ErrBlocked = errors.New("url blocked by ssrf protection")

// errHTTPStatus marks an error caused by a non-200 HTTP status. Such
// errors are "real answers" and must not be retried (review fix:
// retrying 403/404 only wastes the timeout).
var errHTTPStatus = errors.New("http status error")

// MaxRedirects limits redirect hops per request; settable from config
// (§21, MAX_REDIRECTS). Each redirect target is SSRF-validated.
var MaxRedirects = 5

// Chromium-family browser UA WITHOUT any bot-revealing suffix: the
// "…Metasearch/1.0" traceable suffix got Mojeek/Ecosia/Yandex captcha
// walls instantly, while DDG/Brave/Bing accept plain Chrome UAs.
const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"

var client *http.Client

func init() {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		// Redirects are validated per-request via CheckRedirect below.
	}
	client = &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
	}
}

// Client returns the shared HTTP client.
func Client() *http.Client { return client }

// UserAgent returns the descriptive UA used for all outbound requests.
func UserAgent() string { return userAgent }

// isPrivateIP reports whether ip belongs to a blocked range: loopback,
// private, link-local, unspecified, or IPv6 link/metadata ranges (§22).
func isPrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	blocked := []string{
		"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
		"169.254.0.0/16", "0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24",
		"198.18.0.0/15", "224.0.0.0/4", "240.0.0.0/4", "::1/128",
		"fe80::/10", "fc00::/7", "ff00::/8",
	}
	for _, cidr := range blocked {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			continue
		}
		if network.Contains(ip) {
			return true
		}
	}
	return ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

// CheckURL validates a URL against SSRF rules: only http/https, and the
// resolved host must not be local/private. Hostnames are resolved to
// catch DNS-based bypasses.
func CheckURL(raw string) error {
	s := raw
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return fmt.Errorf("%w: only http/https allowed", ErrBlocked)
	}
	host := hostOf(s)
	if host == "" {
		return fmt.Errorf("%w: empty host", ErrBlocked)
	}
	if host == "localhost" || strings.EqualFold(host, "metadata.google.internal") {
		return fmt.Errorf("%w: local host blocked", ErrBlocked)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isPrivateIP(ip) {
			return fmt.Errorf("%w: private address blocked", ErrBlocked)
		}
		return nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		// If DNS fails the request will fail anyway; allow through so
		// the normal error surfaces.
		return nil
	}
	for _, ip := range ips {
		if isPrivateIP(ip) {
			return fmt.Errorf("%w: resolves to private address", ErrBlocked)
		}
	}
	return nil
}

func hostOf(raw string) string {
	s := raw
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return h
	}
	return s
}

// Get performs a GET with SSRF validation on the initial URL and on
// every redirect, size-limited body read, and the given timeout.
func Get(ctx context.Context, url string, timeout time.Duration, maxBytes int64) (*http.Response, []byte, error) {
	return GetWithHeaders(ctx, url, nil, timeout, maxBytes)
}

// GetWithHeaders is Get with extra request headers (used e.g. for the
// Marginalia API-Key header). SSRF validation applies to the initial
// URL and every redirect; the body read is size-limited.
func GetWithHeaders(ctx context.Context, url string, extra map[string]string, timeout time.Duration, maxBytes int64) (*http.Response, []byte, error) {
	return doGetRequest(ctx, url, extra, nil, timeout, maxBytes)
}

// GetWithCookies is Get with explicit cookies (Anubis session).
func GetWithCookies(ctx context.Context, url string, cookies []*http.Cookie, timeout time.Duration, maxBytes int64) (*http.Response, []byte, error) {
	return doGetRequest(ctx, url, nil, cookies, timeout, maxBytes)
}

// GetNoRedirect is Get but does not follow redirects — needed when
// Set-Cookie headers arrive on a 302 (Anubis pass-challenge).
func GetNoRedirect(ctx context.Context, url string, timeout time.Duration, maxBytes int64) (*http.Response, []byte, error) {
	return doRequestNoRedirect(ctx, url, nil, nil, timeout, maxBytes)
}

// GetWithCookiesNoRedirect is GetNoRedirect with request cookies.
func GetWithCookiesNoRedirect(ctx context.Context, url string, cookies []*http.Cookie, timeout time.Duration, maxBytes int64) (*http.Response, []byte, error) {
	return doRequestNoRedirect(ctx, url, nil, cookies, timeout, maxBytes)
}

// doRequestNoRedirect performs the GET without following redirects;
// any response (including 3xx) is returned with its cookies. Uses a
// FRESH connection (no shared keep-alive) because some servers funnel
// a repeat request down the same pipelined connection and stall.
func doRequestNoRedirect(ctx context.Context, url string, extra map[string]string, cookies []*http.Cookie, timeout time.Duration, maxBytes int64) (*http.Response, []byte, error) {
	if err := CheckURL(url); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	setBrowserHeaders(req)
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	c := &http.Client{
		Transport: &http.Transport{Proxy: client.Transport.(*http.Transport).Proxy, DisableKeepAlives: true, TLSHandshakeTimeout: 5 * time.Second},
		Timeout:   30 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse // do not follow
		},
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return resp, nil, err
	}
	if int64(len(body)) > maxBytes {
		body = body[:maxBytes]
	}
	return resp, body, nil
}

// doGetRequest is the shared implementation behind the Get variants.
func doGetRequest(ctx context.Context, url string, extra map[string]string, cookies []*http.Cookie, timeout time.Duration, maxBytes int64) (*http.Response, []byte, error) {
	if err := CheckURL(url); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	setBrowserHeaders(req)
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		resp, body, err := doGet(req, maxBytes)
		if err == nil {
			return resp, body, nil
		}
		lastErr = err
		// No retry when the request is unrecoverable: caller canceled,
		// deadline exceeded, or the server already answered (a 403 will
		// not turn into a 200 on retry).
		if ctx.Err() != nil || errors.Is(err, errHTTPStatus) {
			break
		}
	}
	return nil, nil, lastErr
}

// setBrowserHeaders applies the minimal set a real Chromium sends so
// bot-filters (header-order/TLS fingerprints aside) see a normal GET:
// UA plus Accept/Accept-Language. Used by every request helper.
func setBrowserHeaders(req *http.Request) {
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,ru;q=0.8")
}

func doGet(req *http.Request, maxBytes int64) (*http.Response, []byte, error) {
	c := &http.Client{ //nolint:govet // per-request client reusing shared transport
		Timeout: 30 * time.Second,
		Transport: func() http.RoundTripper {
			// Fresh connection per request, based on the DEFAULT
			// transport (not the shared one): the shared transport's
			// pooled keep-alive connections stall repeat requests to
			// Anubis-protected hosts right after pass-challenge, and
			// ForceAttemptHTTP2 must stay enabled for h2-only servers.
			t := http.DefaultTransport.(*http.Transport).Clone()
			t.DisableKeepAlives = true
			t.Proxy = http.ProxyFromEnvironment
			return t
		}(),
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > MaxRedirects {
				return errors.New("too many redirects")
			}
			return CheckURL(r.URL.String())
		},
	}
	resp, err := c.Do(req)
	if err != nil {
		// Unwrap redirect-blocked errors for cleaner reporting.
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return resp, nil, fmt.Errorf("%w: %d", errHTTPStatus, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return resp, nil, err
	}
	if int64(len(body)) > maxBytes {
		body = body[:maxBytes]
	}
	return resp, body, nil
}
