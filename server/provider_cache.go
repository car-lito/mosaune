package main

import (
	"context"
	"database/sql"
	"time"
)

// providerCacheLimits bound the network cache shared by every provider
// (provider_cache, E3 lot 5b): Total for all of them together, PerProvider for
// the share one provider may hold, so a single busy provider cannot fill the
// whole cache.
//
// PROVISIONAL values: the global ceiling is the historical 16 MiB; the share
// is a quarter of it. The final thresholds come from the ARM64 measurements
// planned in E3-AUDIT (lot 5c).
var providerCacheLimits = struct{ Total, PerProvider int64 }{Total: 16 << 20, PerProvider: 4 << 20}

// providerCacheKept marks entries kept past expiry: an image reference with an
// image (fallback when the source is unavailable, pinned visuals and their
// credits). They count in every limit but are never evicted here.
const providerCacheKept = `(key LIKE 'visual-image:v2:%' AND length(body)>0)`

// storeProviderCache writes one cache entry within both limits. Expired
// entries are dropped first. When the provider's share is full, its own
// oldest evictable entries make room; entries of other providers are never
// touched. If the entry still does not fit (larger than the share, share
// taken by kept entries, or global ceiling reached), nothing is written and
// stored is false.
func storeProviderCache(ctx context.Context, db *sql.DB, provider, key string, body []byte, expires time.Time) (stored bool, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if stored, err = putProviderCache(ctx, tx, provider, key, body, expires); err != nil || !stored {
		return false, err
	}
	return true, tx.Commit()
}

// storeProviderImage keeps a fetched image and the cache entry that refers to
// it as one result (#30): both are written in the same transaction, so a
// refused entry leaves no new image in the shared artwork storage. An image
// already stored there (same content) is reused and never removed. entry
// builds the cache key and body from the image id.
//
// It returns the image id and its normalized bytes whenever the data is a
// usable image, so a caller may still show it once without keeping it; stored
// tells whether the image and its entry were written.
func storeProviderImage(ctx context.Context, db *sql.DB, provider string, data []byte, entry func(imageID string) (string, []byte), expires time.Time) (imageID string, image []byte, stored bool, err error) {
	imageID, image, err = prepareArtwork(data)
	if err != nil || imageID == "" {
		return "", nil, false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return imageID, image, false, err
	}
	defer tx.Rollback()
	if ok, err := insertArtwork(ctx, tx, imageID, image); err != nil || !ok {
		return imageID, image, false, err
	}
	key, body := entry(imageID)
	if ok, err := putProviderCache(ctx, tx, provider, key, body, expires); err != nil || !ok {
		return imageID, image, false, err
	}
	if err = tx.Commit(); err != nil {
		return imageID, image, false, err
	}
	return imageID, image, true, nil
}

// putProviderCache applies the limits inside the caller's transaction; the
// caller commits only when stored is true.
func putProviderCache(ctx context.Context, tx *sql.Tx, provider, key string, body []byte, expires time.Time) (stored bool, err error) {
	size := int64(len(body))
	limits := providerCacheLimits
	if size > limits.PerProvider || size >= limits.Total {
		return false, nil
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM provider_cache WHERE expires<? AND NOT `+providerCacheKept, time.Now().Unix()); err != nil {
		return false, err
	}
	var kept int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(length(body)),0) FROM provider_cache WHERE provider=? AND key<>? AND `+providerCacheKept, provider, key).Scan(&kept); err != nil {
		return false, err
	}
	room := limits.PerProvider - size - kept
	if room < 0 {
		return false, nil
	}
	// Keep the provider's most durable evictable entries within room; drop the rest.
	if _, err = tx.ExecContext(ctx, `DELETE FROM provider_cache WHERE provider=? AND key IN (
		SELECT key FROM (
			SELECT key, SUM(length(body)) OVER (ORDER BY expires DESC, key) AS total
			FROM provider_cache WHERE provider=? AND key<>? AND NOT `+providerCacheKept+`
		) WHERE total>?)`, provider, provider, key, room); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO provider_cache(provider,key,body,expires) SELECT ?,?,?,? WHERE (SELECT COALESCE(SUM(length(body)),0) FROM provider_cache WHERE NOT (provider=? AND key=?))+?<?`,
		provider, key, body, expires.Unix(), provider, key, size, limits.Total)
	if err != nil {
		return false, err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return false, e
	}
	return true, nil
}
