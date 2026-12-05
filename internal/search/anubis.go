// anubis.go solves the Anubis proof-of-work interstitial (used by
// Startpage and other sites) so the Google index behind it becomes
// reachable without a browser or any API key.
//
// Protocol (reverse-engineered from the browser JS, main.mjs):
//  1. GET the protected page → HTML shell + <script type="application/json"
//     id="anubis_challenge">{"rules":{...},"challenge":{...}}</script>
//     and a session cookie.
//  2. The client repeatedly hashes sha256(challenge.randomData + nonce)
//     (nonce as decimal string) until the hex digest starts with
//     `difficulty` zero bits.
//  3. GET /.within.website/x/cmd/anubis/api/pass-challenge?id=…
//     &response=<hex>&nonce=<n>&redir=…&elapsedTime=…
//     The API sets an access cookie (ogh + within.website-x-cmd-anubis-cookie)
//     and answers "ok".
//  4. Retrying the original URL with those cookies returns real content.
package search

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/FrantFranty/iris/internal/httpx"
)

// anubisSession carries the cookies earned by solving a challenge.
type anubisSession struct {
	cookies []*http.Cookie
	expiry  time.Time
}

// anubisCookieJar caches solved sessions per host for an hour.
var anubisCookieJar syncMap // host -> *anubisSession

type syncMap struct {
	m map[string]*anubisSession
}

func (s *syncMap) load(k string) (*anubisSession, bool) {
	if s.m == nil {
		return nil, false
	}
	v, ok := s.m[k]
	return v, ok
}

func (s *syncMap) store(k string, v *anubisSession) {
	if s.m == nil {
		s.m = map[string]*anubisSession{}
	}
	s.m[k] = v
}

// anubisChallenge mirrors the JSON embedded in the interstitial page.
type anubisChallenge struct {
	Rules struct {
		Algorithm  string `json:"algorithm"`
		Difficulty int    `json:"difficulty"`
	} `json:"rules"`
	Challenge struct {
		ID         string `json:"id"`
		Method     string `json:"method"`
		RandomData string `json:"randomData"`
		Difficulty int    `json:"difficulty"`
	} `json:"challenge"`

	// Solved ticket state (filled by anubisRedeem).
	nonce  string
	digest string
}

var anubisChallengeRe = regexp.MustCompile(
	`(?is)<script[^>]*id="anubis_challenge"[^>]*>(.*?)</script>`)

// anubisPage reports whether body is the PoW interstitial.
func anubisPage(body []byte) (*anubisChallenge, bool) {
	m := anubisChallengeRe.FindSubmatch(body)
	if m == nil {
		return nil, false
	}
	var ch anubisChallenge
	if err := json.Unmarshal(m[1], &ch); err != nil {
		return nil, false
	}
	if ch.Challenge.ID == "" || ch.Challenge.RandomData == "" {
		return nil, false
	}
	return &ch, true
}

// anubisSolve finds a nonce whose sha256(randomData + nonce) hex digest
// has the leading zero bits required by difficulty. Returns the nonce
// string and digest. Parallel across all cores.
func anubisSolve(randomData string, difficulty int) (string, string) {
	workers := runtime.NumCPU()
	if workers < 1 {
		workers = 1
	}
	var found atomic.Bool
	var nonceStr, digestHex atomic.Value

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			base := uint64(w) << 40 // far-apart ranges per worker
			for i := uint64(0); i < 1<<40; i++ {
				if found.Load() {
					return
				}
				nonce := base + i
				ns := strconv.FormatUint(nonce, 10)
				sum := sha256.Sum256([]byte(randomData + ns))
				if anubisDifficultyOK(sum, difficulty) {
					if found.CompareAndSwap(false, true) {
						nonceStr.Store(ns)
						digestHex.Store(hex.EncodeToString(sum[:]))
					}
					return
				}
			}
		}(w)
	}
	wg.Wait()
	ns, _ := nonceStr.Load().(string)
	dh, _ := digestHex.Load().(string)
	return ns, dh
}

// anubisDifficultyOK checks the digest against the difficulty. The
// browser JS computes the target probability as 16^-difficulty, i.e.
// difficulty counts leading HEX ZERO digits (4 bits each), not bits.
// Difficulty 6 → 24 leading zero bits (3 zero bytes).
func anubisDifficultyOK(sum [32]byte, difficulty int) bool {
	if difficulty <= 0 {
		return true
	}
	fullBytes := difficulty / 2 // 2 hex digits per byte
	halfNibble := difficulty%2 == 1
	for i := 0; i < fullBytes; i++ {
		if sum[i] != 0 {
			return false
		}
	}
	if halfNibble && sum[fullBytes]>>4 != 0 { // one more hex digit
		return false
	}
	return true
}

// anubisRedeem solves the challenge and redeems it for access cookies.
// bootstrapCookies are the session cookies the challenge was issued
// with (they MUST ride along); redir must be the request URI of the
// page the challenge was fetched from — any other value (e.g. "/" when
// the challenge came from /sp/search) makes the server answer 500.
// elapsedTime is the plausible solve duration the server sanity-checks.
func anubisRedeem(ctx context.Context, base string, ch *anubisChallenge,
	bootstrapCookies []*http.Cookie, redir string, timeout time.Duration) ([]*http.Cookie, error) {

	solveStart := time.Now()
	nonce, digest := anubisSolve(ch.Challenge.RandomData, ch.Challenge.Difficulty)
	elapsed := time.Since(solveStart).Milliseconds()
	if elapsed < 30 {
		elapsed = 30
	}
	dbgf("anubis solved difficulty=%d nonce=%s in %s", ch.Challenge.Difficulty, nonce, time.Since(solveStart).Round(time.Millisecond))
	if nonce == "" {
		return nil, errors.New("anubis: pow solve failed")
	}
	ch.nonce, ch.digest = nonce, digest

	// Redeem: pass-challenge sets the access cookies. Three details
	// matter: (a) the bootstrap cookies MUST ride along — the server
	// binds the challenge to that session; (b) redirects must NOT be
	// followed because Set-Cookie arrives on the 302 itself and Go's
	// client drops response cookies on redirect chains; (c) redir must
	// equal the original request URI and elapsedTime must look human.
	passURL := base + "/.within.website/x/cmd/anubis/api/pass-challenge?" + url.Values{
		"id":          {ch.Challenge.ID},
		"response":    {digest},
		"nonce":       {nonce},
		"redir":       {redir},
		"elapsedTime": {fmtInt(int(max64(elapsed, 150)))},
	}.Encode()
	pResp, _, err := httpx.GetWithCookiesNoRedirect(ctx, passURL, bootstrapCookies, timeout, 64<<10)
	if err != nil {
		return nil, fmt.Errorf("anubis: pass-challenge: %w", err)
	}
	dbgf("anubis pass-challenge http=%d cookies_earned=%d", pResp.StatusCode, len(pResp.Cookies()))
	statusOK := pResp.StatusCode == http.StatusOK || pResp.StatusCode == http.StatusFound || pResp.StatusCode == http.StatusSeeOther
	if !statusOK {
		return nil, fmt.Errorf("anubis: pass-challenge http %d", pResp.StatusCode)
	}
	return append(append([]*http.Cookie{}, pResp.Cookies()...), bootstrapCookies...), nil
}

// max64 returns the larger of two int64 values.
func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// anubisRefetchViaRedir re-fetches rawurl by replaying the pass
// challenge WITH redirect following on a single fresh client: the 302
// lands on rawurl over the same connection and comes back 200 with the
// real results page (browser-equivalent flow, probe-verified).
func anubisRefetchViaRedir(ctx context.Context, base string, ch *anubisChallenge,
	cookies []*http.Cookie, u *url.URL, timeout time.Duration, maxBytes int64) ([]byte, error) {

	passURL := base + "/.within.website/x/cmd/anubis/api/pass-challenge?" + url.Values{
		"id":          {ch.Challenge.ID},
		"response":    {ch.digest},
		"nonce":       {ch.nonce},
		"redir":       {u.RequestURI()},
		"elapsedTime": {"250"},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, passURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", httpx.UserAgent())
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,ru;q=0.8")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableKeepAlives = false // keep the redirect on the same conn
	cli := &http.Client{Transport: tr, Timeout: timeout}
	r, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, maxBytes))
	if err != nil {
		return nil, err
	}
	if _, still := anubisPage(b); still {
		return nil, errors.New("anubis: challenge returned after redirect pass")
	}
	return b, nil
}

// anubisPass performs the full handshake against the host of rawurl:
// fetch page (challenge), solve, pass-challenge, return earned cookies.
func anubisPass(ctx context.Context, rawurl string, timeout time.Duration) (*anubisSession, error) {
	u, err := url.Parse(rawurl)
	if err != nil {
		return nil, err
	}
	base := u.Scheme + "://" + u.Host

	// 1. Fetch the interstitial to obtain a fresh challenge + cookies.
	resp, body, err := httpx.Get(ctx, base+"/sp/search?query=_anubis_bootstrap", timeout, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("anubis: bootstrap: %w", err)
	}
	ch, ok := anubisPage(body)
	if !ok {
		return nil, errors.New("anubis: no challenge found in bootstrap page")
	}

	// 2+3. Solve PoW and redeem the ticket.
	cookies, err := anubisRedeem(ctx, base, ch, resp.Cookies(), "/", timeout)
	if err != nil {
		return nil, err
	}
	sess := &anubisSession{cookies: cookies, expiry: time.Now().Add(time.Hour)}
	if len(sess.cookies) == 0 {
		return nil, errors.New("anubis: no cookies earned")
	}
	anubisCookieJar.store(u.Host, sess)
	return sess, nil
}

// anubisGet performs an authenticated GET: fetch rawurl; if the answer
// is a challenge, solve it inline (no extra fetch), redeem with the
// cookies the challenge came with, then re-fetch with earned cookies.
// PageIsChallenge reports whether body is an Anubis challenge page
// (exported for diagnostics tools).
func PageIsChallenge(body []byte) (*anubisChallenge, bool) {
	return anubisPage(body)
}

// Cached sessions are reused when present.
func anubisGet(ctx context.Context, rawurl string, timeout time.Duration, maxBytes int64) ([]byte, error) {
	u, err := url.Parse(rawurl)
	if err != nil {
		return nil, err
	}
	base := u.Scheme + "://" + u.Host

	// First fetch doubles as the challenge fetch: one round-trip either
	// yields content (session alive) or a fresh challenge bound to the
	// fresh session cookies in the SAME response. Those fresh cookies
	// are the bootstrap set — stale jar cookies cause http 500 on pass.
	resp, body, err := httpx.Get(ctx, rawurl, timeout, maxBytes)
	if err != nil {
		return nil, err
	}
	ch, isChallenge := anubisPage(body)
	if !isChallenge {
		return body, nil // already authenticated (or not anubis at all)
	}
	dbgf("anubis: challenge served inline, bootstrap_cookies=%d", len(resp.Cookies()))

	// redir MUST match the request URI the challenge was issued for;
	// bootstrap cookies MUST be the session the challenge was bound to.
	bootstrap := resp.Cookies()
	cookies, rerr := anubisRedeem(ctx, base, ch, bootstrap, u.RequestURI(), timeout)
	if rerr != nil {
		return nil, rerr
	}
	anubisCookieJar.store(u.Host, &anubisSession{cookies: cookies, expiry: time.Now().Add(time.Hour)})

	// The authenticated page comes back as the 302 target of a SECOND
	// pass-challenge replay with redirects followed on one connection
	// (browser-equivalent; direct re-GETs stall — probe-verified).
	body, ferr := anubisRefetchViaRedir(ctx, base, ch, cookies, u, timeout, maxBytes)
	if ferr != nil {
		return nil, ferr
	}
	if _, still := anubisPage(body); still {
		return nil, errors.New("anubis: challenge returned after pass")
	}
	return body, nil
}
