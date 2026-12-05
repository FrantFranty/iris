package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSetGet(t *testing.T) {
	c, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.Set("search", "k", map[string]int{"n": 1})
	data, ok := c.Get("search", "k", time.Hour)
	if !ok {
		t.Fatal("cache miss after Set")
	}
	if len(data) == 0 {
		t.Fatal("empty cached data")
	}
}

func TestExpiration(t *testing.T) {
	dir := t.TempDir()
	c, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	c.Set("pages", "k", "v")
	// Backdate the file beyond TTL.
	p := filepath.Join(dir, "pages")
	entries, _ := os.ReadDir(p)
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(filepath.Join(p, entries[0].Name()), old, old)
	if _, ok := c.Get("pages", "k", time.Hour); ok {
		t.Fatal("expired entry still returned")
	}
}

func TestDistinctNamespaces(t *testing.T) {
	c, _ := New(t.TempDir())
	c.Set("search", "q", "A")
	c.Set("llm", "q", "B")
	if v, _ := c.Get("search", "q", time.Hour); string(v) != `"A"` {
		t.Errorf("search namespace corrupted: %s", v)
	}
	if v, _ := c.Get("llm", "q", time.Hour); string(v) != `"B"` {
		t.Errorf("llm namespace corrupted: %s", v)
	}
}
