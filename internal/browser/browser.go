// Package browser manages a real Chromium-family browser (system
// Chrome/Edge when present, else a downloaded Chromium) via go-rod.
// Some engines (Yandex, Google, Startpage, Ecosia) are unreachable
// from plain HTTP clients — their JS-behavioral bot checks only pass
// in a real browser environment. The browser is lazily started on
// first use and shared by all sources; pages are taken/returned
// through a mutex-guarded pool so concurrent sources don't collide.
package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/defaults"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/go-rod/rod/lib/proto"
	"github.com/go-rod/stealth"
)

// Config controls the shared browser instance.
type Config struct {
	// Enabled gates the whole browser subsystem (BROWSER_ENABLE).
	Enabled bool
	// Headless runs without a visible window. Headed (false) passes
	// Google/Yandex bot checks far more reliably — the default.
	Headless bool
	// Dir stores the downloaded Chromium + profile (BROWSER_DIR, default ./browser).
	Dir string
	// Timeout bounds a single page navigation+render (BROWSER_TIMEOUT_SEC, default 30).
	Timeout time.Duration
	// PoolSize caps simultaneously open tabs (default 3).
	PoolSize int
	// Proxy passed to the browser (BROWSER_PROXY, e.g. socks5://127.0.0.1:2080).
	// When empty the system/Windows proxy is ignored so navigation goes direct.
	Proxy string
	// CDP attaches to an ALREADY RUNNING browser instead of launching
	// one: either a ws:// URL or host:port of a --remote-debugging-port
	// endpoint (BROWSER_CDP). The user's real profile = best anti-bot.
	CDP string
}

// DefaultConfig returns zero-config values.
func DefaultConfig() Config {
	return Config{Enabled: true, Headless: true, Dir: "browser", Timeout: 30 * time.Second, PoolSize: 3}
}

// Manager owns the browser process and the page pool.
type Manager struct {
	cfg      Config
	mu       sync.Mutex
	browser  *rod.Browser
	pool     []*rod.Page
	inUse    map[*rod.Page]bool
	maxPages int
}

// New creates a Manager; the browser itself starts lazily on first Use.
func New(cfg Config) *Manager {
	if cfg.Dir == "" {
		cfg.Dir = "browser"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.PoolSize <= 0 {
		cfg.PoolSize = 3
	}
	return &Manager{cfg: cfg, inUse: map[*rod.Page]bool{}, maxPages: cfg.PoolSize}
}

// Enabled reports whether the browser subsystem may start.
func (m *Manager) Enabled() bool { return m != nil && m.cfg.Enabled }

// ensure starts the browser once. Attach mode (CDP) wins, then the
// system Chrome/Edge, then a rod-downloaded Chromium. The profile is
// persistent so solved captchas/cookies survive restarts.
func (m *Manager) ensure() error {
	if m.browser != nil {
		return nil
	}
	if err := os.MkdirAll(m.cfg.Dir, 0o755); err != nil {
		return fmt.Errorf("browser dir: %w", err)
	}
	// Stealth defaults: a normal-looking viewport and locale.
	defaults.Show = !m.cfg.Headless

	var b *rod.Browser
	if m.cfg.CDP != "" {
		ws, err := resolveCDP(m.cfg.CDP)
		if err != nil {
			return err
		}
		b = rod.New().ControlURL(ws)
		if err := b.Connect(); err != nil {
			return fmt.Errorf("browser attach %s: %w", m.cfg.CDP, err)
		}
		m.browser = b
		log.Printf("[browser] attached to existing browser at %s", m.cfg.CDP)
		return nil
	}

	var url string
	var err error
	launch := func() *launcher.Launcher {
		l := launcher.New().
			Headless(m.cfg.Headless).
			Set(flags.Flag("disable-blink-features"), "AutomationControlled").
			Set(flags.Flag("user-data-dir"), filepath.Join(m.cfg.Dir, "profile"))
		if m.cfg.Proxy != "" {
			l = l.Proxy(m.cfg.Proxy)
		} else {
			// Windows system proxy (registry, e.g. 127.0.0.1:2080 from a
			// VPN client that is no longer running) breaks Chromium with
			// ERR_PROXY_CONNECTION_FAILED — disable proxying outright.
			l = l.Set(flags.Flag("no-proxy-server"))
		}
		return l
	}
	if path, has := launcher.LookPath(); has && path != "" {
		// System browser — zero download, real-user fingerprint.
		url, err = launch().Bin(path).Launch()
	} else {
		// Managed Chromium: downloaded once by rod, profile kept local
		// so cookies persist across runs (fewer captcha walls).
		url, err = launch().Launch()
	}
	if err != nil {
		return fmt.Errorf("browser launch: %w", err)
	}
	b = rod.New().ControlURL(url)
	if err := b.Connect(); err != nil {
		return fmt.Errorf("browser connect: %w", err)
	}
	m.browser = b
	log.Printf("[browser] started (headless=%v) — окна браузера появляются во время поиска; решите капчу один раз, профиль запомнит", m.cfg.Headless)
	return nil
}

// resolveCDP turns "host:port" into a full ws endpoint via /json/version.
func resolveCDP(cdp string) (string, error) {
	if strings.HasPrefix(cdp, "ws://") || strings.HasPrefix(cdp, "wss://") {
		return cdp, nil
	}
	u := cdp
	if !strings.HasPrefix(u, "http") {
		u = "http://" + u
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(strings.TrimRight(u, "/") + "/json/version")
	if err != nil {
		return "", fmt.Errorf("browser cdp %s: %w", cdp, err)
	}
	defer resp.Body.Close()
	var v struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || v.WebSocketDebuggerURL == "" {
		return "", fmt.Errorf("browser cdp %s: no webSocketDebuggerUrl", cdp)
	}
	return v.WebSocketDebuggerURL, nil
}

// Use runs fn with a page from the pool. Pages render with the stealth
// JS injected (hides webdriver traces). The page returns to the pool
// afterwards; navigation errors are wrapped with context.
func (m *Manager) Use(ctx context.Context, url string, fn func(p *rod.Page) error) error {
	if !m.Enabled() {
		return fmt.Errorf("browser disabled")
	}
	m.mu.Lock()
	if err := m.ensure(); err != nil {
		m.mu.Unlock()
		return err
	}
	// Reuse an idle page or open a new one under the cap.
	var page *rod.Page
	for _, p := range m.pool {
		if !m.inUse[p] {
			page = p
			break
		}
	}
	if page == nil && len(m.pool) < m.maxPages {
		p, err := m.browser.Page(proto.TargetCreateTarget{})
		if err != nil {
			m.mu.Unlock()
			return fmt.Errorf("browser page: %w", err)
		}
		m.pool = append(m.pool, p)
		page = p
	}
	if page == nil {
		// All pages busy — share the first one sequentially.
		page = m.pool[0]
	}
	m.inUse[page] = true
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.inUse[page] = false
		m.mu.Unlock()
	}()

	p, err := stealth.Page(m.browser)
	if err != nil {
		return fmt.Errorf("stealth page: %w", err)
	}
	if err := p.Context(ctx).Navigate(url); err != nil {
		return fmt.Errorf("navigate: %w", err)
	}
	if err := p.Context(ctx).WaitLoad(); err != nil {
		return fmt.Errorf("wait load: %w", err)
	}
	// Give late JS (search hydration) a beat to settle.
	_ = p.Context(ctx).WaitIdle(2 * time.Second)
	return fn(p)
}

// Warmup launches the browser in the background so the first search
// doesn't pay the ~1-2s cold-start cost.
func (m *Manager) Warmup() {
	if !m.Enabled() {
		return
	}
	go func() {
		m.mu.Lock()
		err := m.ensure()
		m.mu.Unlock()
		if err != nil {
			log.Printf("[browser] warmup failed: %v", err)
		}
	}()
}

// Close shuts the browser down (called on server exit).
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.browser != nil {
		_ = m.browser.Close()
		m.browser = nil
		m.pool = nil
		m.inUse = map[*rod.Page]bool{}
	}
}
