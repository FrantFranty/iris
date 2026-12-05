// cache.go implements the lightweight filesystem cache (§38): search
// results, fetched pages and AI reports, keyed by SHA-256 of the
// request, with configurable TTLs (§39). No external database.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Cache is a directory-backed TTL cache.
type Cache struct {
	dir string
}

// New creates (or reuses) the cache directory layout:
// cache/search, cache/pages, cache/llm.
func New(base string) (*Cache, error) {
	c := &Cache{dir: base}
	for _, sub := range []string{"search", "pages", "llm"} {
		if err := os.MkdirAll(filepath.Join(base, sub), 0o755); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *Cache) key(namespace, raw string) string {
	h := sha256.Sum256([]byte(namespace + "|" + raw))
	return hex.EncodeToString(h[:])
}

func (c *Cache) path(namespace, key string) string {
	return filepath.Join(c.dir, namespace, key+".json")
}

// Get returns the cached value bytes if present and not expired.
func (c *Cache) Get(namespace, rawKey string, ttl time.Duration) ([]byte, bool) {
	p := c.path(namespace, c.key(namespace, rawKey))
	fi, err := os.Stat(p)
	if err != nil {
		return nil, false
	}
	if time.Since(fi.ModTime()) > ttl {
		os.Remove(p) // lazy expiration
		return nil, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	return data, true
}

// Set stores a value; failures are non-fatal (cache is best-effort).
func (c *Cache) Set(namespace, rawKey string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		return
	}
	tmp := c.path(namespace, c.key(namespace, rawKey)) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	os.Rename(tmp, c.path(namespace, c.key(namespace, rawKey)))
}
