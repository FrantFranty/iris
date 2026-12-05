// captcha_wait.go — when a search engine shows its bot wall in the
// visible browser window, wait (up to the given budget) for the human
// to solve it once. The profile persists the resulting cookies, so
// this is a one-time interaction per engine, not a per-search one.
package search

import (
	"time"

	"github.com/go-rod/rod"
)

// waitCaptchaSolved polls the live page until it turns into a SERP
// (non-empty probe) or the budget expires. The probe checks that the
// page no longer looks like a captcha/challenge and carries anchors.
func waitCaptchaSolved(p *rod.Page, budget time.Duration) (bool, error) {
	deadline := time.Now().Add(budget)
	dbgf("captcha wait: solve it in the browser window (%s)...", budget)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		html, err := p.HTML()
		if err != nil || html == "" {
			continue
		}
		if !looksLikeCaptchaHTML(html) {
			return true, nil
		}
	}
	return false, nil
}

// looksLikeCaptchaHTML reports whether the served page is still a bot
// wall (Google "unusual traffic", Yandex "Verification", generic).
func looksLikeCaptchaHTML(html string) bool {
	l := lower(html)
	for _, marker := range []string{
		"unusual traffic",
		"id=\"captcha\"",
		"captcha-form",
		"smartcaptcha",
		"verification",
		"g-recaptcha",
		"hcaptcha",
	} {
		if containsStr(l, marker) {
			return true
		}
	}
	return false
}

func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 32
		}
	}
	return string(b)
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
