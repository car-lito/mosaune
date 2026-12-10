package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"net/url"
	"time"
)

// Credited images (#12). A workflow reference ("visual:…") is mutable: the
// source may answer with another image and another credit later. When an
// image is shown with its credit, the host stores the bytes in the shared
// artwork storage and records which reference produced which image with
// which credit. The page then points at that stored image; loading it never
// runs the workflow again, so the credit shown always describes the image
// served.

// pinnedVisualKey is kept like positive image entries of the shared cache
// (prefix visual-image:v2:), within its global size limit.
func pinnedVisualKey(ref, imageID string) string {
	return "visual-image:v2:pinned:" + imageID + ":" + ref
}

func pinnedAssetURL(provider, ref, imageID string) string {
	return assetURL(provider, ref) + "&image=" + url.QueryEscape(imageID)
}

var errPinnedImage = errors.New("Image non conservée.")

// pinVisual stores the image and its credit as one result, under the
// provider's commit guard: nothing is written after deactivation, consent
// withdrawal or package change.
func (p *genericProvider) pinVisual(ctx context.Context, ref string, data []byte, credit visual.Credit) (string, error) {
	unlock, err := providerCommit(ctx)
	if err != nil {
		return "", err
	}
	defer unlock()
	raw, _ := json.Marshal(credit)
	// Image and credit are written together: a refused credit leaves no new
	// image behind, and an image already shared stays as it was (#30).
	imageID, _, stored, err := storeProviderImage(ctx, p.owner.db, p.id, data, func(imageID string) (string, []byte) {
		return pinnedVisualKey(ref, imageID), raw
	}, time.Now().Add(7*24*time.Hour))
	if err != nil || !stored {
		return "", errPinnedImage
	}
	return imageID, nil
}

// pinnedImage returns the stored image recorded for this reference, or an
// error: never the result of a new workflow run.
func (c *catalog) pinnedImage(ctx context.Context, p MetadataProvider, ref, imageID string) ([]byte, error) {
	if _, err := hex.DecodeString(imageID); len(imageID) != 64 || err != nil {
		return nil, errPinnedImage
	}
	var credit []byte
	if c.db.QueryRowContext(ctx, `SELECT body FROM provider_cache WHERE provider=? AND key=? AND length(body)>0`, p.Info().ID, pinnedVisualKey(ref, imageID)).Scan(&credit) != nil {
		return nil, errPinnedImage
	}
	var data []byte
	if c.db.QueryRowContext(ctx, `SELECT data FROM artwork WHERE id=?`, imageID).Scan(&data) != nil {
		return nil, errPinnedImage
	}
	return data, nil
}
