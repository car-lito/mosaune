package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// E3 lot 5b: each provider holds at most its share of the network cache,
// inside the global ceiling. A full share evicts only that provider's oldest
// evictable entries; kept images and other providers are never touched.
func TestProviderCacheShare(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	saved := providerCacheLimits
	t.Cleanup(func() { providerCacheLimits = saved })
	providerCacheLimits.Total, providerCacheLimits.PerProvider = 1000, 400
	now := time.Now()
	store := func(provider, key string, size int, ttl time.Duration) bool {
		t.Helper()
		stored, err := storeProviderCache(ctx, c.db, provider, key, bytes.Repeat([]byte("x"), size), now.Add(ttl))
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	used := func(provider string) (total int64, keys []string) {
		t.Helper()
		rows, err := c.db.QueryContext(ctx, `SELECT key,length(body) FROM provider_cache WHERE provider=? ORDER BY key`, provider)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var n int64
			if err := rows.Scan(&k, &n); err != nil {
				t.Fatal(err)
			}
			total += n
			keys = append(keys, k)
		}
		return total, keys
	}

	t.Run("share full evicts the provider's own oldest entries", func(t *testing.T) {
		for i, key := range []string{"a1", "a2", "a3", "a4"} {
			if !store("a", key, 100, time.Duration(i+1)*time.Hour) {
				t.Fatal("within the share", key)
			}
		}
		if !store("b", "b1", 100, time.Minute) {
			t.Fatal("other provider")
		}
		if !store("a", "a5", 150, 5*time.Hour) {
			t.Fatal("full share must make room")
		}
		total, keys := used("a")
		if total > 400 || strings.Join(keys, ",") != "a3,a4,a5" {
			t.Fatal("eviction", total, keys)
		}
		if total, _ := used("b"); total != 100 {
			t.Fatal("another provider's entry evicted", total)
		}
		// Rewriting a key does not count it twice.
		if !store("a", "a5", 150, 6*time.Hour) {
			t.Fatal("rewrite")
		}
		if _, keys := used("a"); strings.Join(keys, ",") != "a3,a4,a5" {
			t.Fatal("rewrite evicted", keys)
		}
		if store("a", "huge", 401, time.Hour) {
			t.Fatal("entry larger than the share stored")
		}
	})

	t.Run("kept images count but are never evicted", func(t *testing.T) {
		if !store("k", "visual-image:v2:pinned:1:ref", 300, time.Hour) || !store("k", "k1", 100, time.Hour) {
			t.Fatal("setup")
		}
		if !store("k", "k2", 100, 2*time.Hour) {
			t.Fatal("evictable room")
		}
		if total, keys := used("k"); total != 400 || strings.Join(keys, ",") != "k2,visual-image:v2:pinned:1:ref" {
			t.Fatal("kept entry", total, keys)
		}
		// Only kept bytes would remain: refused, and nothing was evicted.
		if store("k", "k3", 150, time.Hour) {
			t.Fatal("stored beyond the kept entries")
		}
		if total, keys := used("k"); total != 400 || len(keys) != 2 {
			t.Fatal("refused write changed the cache", total, keys)
		}
	})

	t.Run("global ceiling", func(t *testing.T) {
		// a 350, b 100, k 400: 850 of 1000.
		if store("c", "c1", 150, time.Hour) {
			t.Fatal("global ceiling exceeded")
		}
		if !store("c", "c1", 50, time.Hour) {
			t.Fatal("room left under the ceiling")
		}
		if total, _ := used("a"); total != 350 {
			t.Fatal("global ceiling evicted another provider", total)
		}
	})

	t.Run("expired entries leave", func(t *testing.T) {
		if !store("e", "old", 40, -time.Hour) {
			t.Fatal("setup")
		}
		store("e", "new", 10, time.Hour)
		if _, keys := used("e"); strings.Join(keys, ",") != "new" {
			t.Fatal("expired entry kept", keys)
		}
	})
}

// Every write to the network cache goes through storeProviderCache.
func TestProviderCacheWritesUseTheShare(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "provider_cache.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "INTO provider_cache") {
			t.Fatal("cache written outside storeProviderCache in", name)
		}
	}
}
