package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	visual "mosaune/extensionkit/capabilities/visual/v1"
)

// distinctPicture returns a synthetic image whose stored form differs for
// each shade.
func distinctPicture(shade uint8) []byte {
	im := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			im.Set(x, y, color.RGBA{R: shade, G: 255 - shade, B: 40, A: 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}

// pictureProvider answers every image reference with the picture registered
// for it; nothing else is offered.
type pictureProvider struct {
	id       string
	pictures map[string][]byte
	calls    int
}

func (p *pictureProvider) Info() ProviderInfo { return ProviderInfo{ID: p.id} }
func (p *pictureProvider) Search(context.Context, string, MetadataQuery) ([]MetadataCandidate, error) {
	return nil, errors.New("absent")
}
func (p *pictureProvider) Details(context.Context, string, MetadataSelection) (Metadata, error) {
	return Metadata{}, errors.New("absent")
}
func (p *pictureProvider) Artwork(_ context.Context, _ string, ref string) ([]byte, error) {
	p.calls++
	if data, ok := p.pictures[ref]; ok {
		return data, nil
	}
	return nil, errors.New("absent")
}

// #30: a refused cache entry leaves no new image in the shared storage, and an
// image already shared stays available.
func TestRefusedImageLeavesNoOrphan(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	saved := providerCacheLimits
	t.Cleanup(func() { providerCacheLimits = saved })
	providerCacheLimits.Total, providerCacheLimits.PerProvider = 1<<20, 4096

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := c.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	artworks := func() int { return count(`SELECT COUNT(*) FROM artwork`) }
	has := func(id string) bool { return count(`SELECT COUNT(*) FROM artwork WHERE id=?`, id) == 1 }
	// Fill a provider's share with a kept entry, which is never evicted.
	fill := func(provider string) {
		t.Helper()
		stored, err := storeProviderCache(ctx, c.db, provider, "visual-image:v2:pinned:held:ref", bytes.Repeat([]byte("x"), 4095), time.Now().Add(time.Hour))
		if err != nil || !stored {
			t.Fatal("setup", stored, err)
		}
	}
	free := func(provider string) {
		t.Helper()
		if _, err := c.db.ExecContext(ctx, `DELETE FROM provider_cache WHERE provider=? AND key='visual-image:v2:pinned:held:ref'`, provider); err != nil {
			t.Fatal(err)
		}
	}
	// An image already shared by another part of the catalogue.
	sharedPicture := distinctPicture(7)
	shared, err := storeArtwork(ctx, c.db, sharedPicture)
	if err != nil || shared == "" {
		t.Fatal("shared image", err)
	}

	t.Run("pinVisual", func(t *testing.T) {
		p := &genericProvider{id: "portraits", owner: c}
		fill(p.id)
		before := artworks()
		for shade := uint8(20); shade < 25; shade++ {
			if _, err := p.pinVisual(ctx, "visual:portrait", distinctPicture(shade), visual.Credit{}); !errors.Is(err, errPinnedImage) {
				t.Fatal("pinned beyond the share", err)
			}
		}
		if _, err := p.pinVisual(ctx, "visual:shared", sharedPicture, visual.Credit{}); !errors.Is(err, errPinnedImage) {
			t.Fatal("pinned beyond the share", err)
		}
		if artworks() != before || !has(shared) {
			t.Fatal("refusals changed the shared storage", before, artworks(), has(shared))
		}
		if count(`SELECT COUNT(*) FROM provider_cache WHERE provider=?`, p.id) != 1 {
			t.Fatal("refused credit written")
		}
		// Once room is freed, the image and its credit are kept together.
		free(p.id)
		imageID, err := p.pinVisual(ctx, "visual:portrait", distinctPicture(20), visual.Credit{})
		if err != nil || !has(imageID) || artworks() != before+1 {
			t.Fatal("pin after room was freed", err)
		}
		if data, err := c.pinnedImage(ctx, &pictureProvider{id: p.id}, "visual:portrait", imageID); err != nil || len(data) == 0 {
			t.Fatal("pinned image unavailable", err)
		}
		// The shared image is reused, not duplicated.
		if imageID, err := p.pinVisual(ctx, "visual:shared", sharedPicture, visual.Credit{}); err != nil || imageID != shared || artworks() != before+1 {
			t.Fatal("shared image pinned", imageID, err)
		}
	})

	t.Run("visualImage", func(t *testing.T) {
		p := &pictureProvider{id: "affiches", pictures: map[string][]byte{"/nouvelle.jpg": distinctPicture(90), "/partagee.jpg": sharedPicture}}
		fill(p.id)
		before := artworks()
		for _, ref := range []string{"/nouvelle.jpg", "/partagee.jpg"} {
			// Refused by the share: shown once, kept nowhere.
			if data, err := c.visualImage(ctx, p, ref); err != nil || len(data) == 0 {
				t.Fatal("image not shown", ref, err)
			}
			if count(`SELECT COUNT(*) FROM provider_cache WHERE provider=? AND key=?`, p.id, "visual-image:v2:"+ref) != 0 {
				t.Fatal("refused reference written", ref)
			}
		}
		if artworks() != before || !has(shared) {
			t.Fatal("refusals changed the shared storage", before, artworks(), has(shared))
		}
		// A missing image still gets its short negative entry.
		if _, err := c.visualImage(ctx, p, "/absente.jpg"); err == nil {
			t.Fatal("missing image served")
		}
		free(p.id)
		calls := p.calls
		for _, ref := range []string{"/nouvelle.jpg", "/partagee.jpg"} {
			if data, err := c.visualImage(ctx, p, ref); err != nil || len(data) == 0 {
				t.Fatal("image after room was freed", ref, err)
			}
		}
		if artworks() != before+1 || !has(shared) || count(`SELECT COUNT(*) FROM provider_cache WHERE provider=? AND key LIKE 'visual-image:v2:/%' AND length(body)>0`, p.id) != 2 {
			t.Fatal("image and reference not kept together", artworks())
		}
		// Kept images are now served without a new request.
		for _, ref := range []string{"/nouvelle.jpg", "/partagee.jpg", "/absente.jpg"} {
			_, _ = c.visualImage(ctx, p, ref)
		}
		if p.calls != calls+2 {
			t.Fatal("kept or negative entry ignored", p.calls-calls)
		}
	})
}
