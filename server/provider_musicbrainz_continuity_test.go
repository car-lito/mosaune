package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	mb "mosaune/extensionkit/providers/musicbrainz"
)

// Reproduction of the 0.0.122 review (#16, #17), kept as published: the
// stored cover of a work saved before the migration is still served, and an
// operation of the built-in adapter cannot commit after the migration.
func TestReview122MusicBrainzMigrationContinuity(t *testing.T) {
	key := officialTestKey(t)
	c, _ := testCatalog(t)
	ctx := context.Background()
	h, token := handlerFor(t, c, "video,music")
	legacy := mbSlot(t, c).(*musicBrainzProvider)
	source := &mbFakeSource{}
	legacy.client.Transport = source
	md, err := legacy.Details(ctx, "", MetadataSelection{Kind: "music", ID: mbFixtureRelease})
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.rememberWork(ctx, "music", md, true)
	if err != nil {
		t.Fatal(err)
	}
	// Prove the old reference is valid without filling the host image cache.
	if data, err := legacy.Artwork(ctx, "", md.ArtworkRef); err != nil || len(data) == 0 {
		t.Fatal("legacy image", err)
	}
	// Hold the real provider lease used to authorize storing a result.
	lease, done, err := beginProvider(ctx, legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	pack := mbRelease(t, key, mb.FirstGenericRelease)
	if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	ported := mbSlot(t, c).(*genericProvider)
	ported.client.Transport = source
	grantAccess(t, ported, true)

	t.Run("stored cover survives", func(t *testing.T) {
		if w := call(t, h, "GET", "/api/v1/discovery/works/"+id, token, nil); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if w := call(t, h, "GET", "/api/v1/discovery/works/"+id+"/poster", token, nil); w.Code != 200 {
			t.Errorf("stored album cover lost after migration: status=%d ref=%q oldDetail=%d newDetail=%d", w.Code, md.ArtworkRef, md.DetailVersion, ported.Info().DetailVersion)
		}
	})
	t.Run("old operation cannot commit", func(t *testing.T) {
		if context.Cause(lease) == nil {
			t.Error("old provider lease was not cancelled by migration")
		}
		md.Title = "OLD ADAPTER RESULT AFTER MIGRATION"
		if _, err := c.rememberWork(lease, "music", md, true); err == nil {
			stored, readErr := c.work(ctx, id)
			if readErr != nil {
				t.Fatal(readErr)
			}
			t.Errorf("old adapter committed after migration: title=%q", stored.Metadata.Title)
		}
	})
}

// mbBlocking holds MusicBrainz API requests until released (or cancelled).
type mbBlocking struct {
	inner   http.RoundTripper
	entered chan struct{}
	release chan struct{}
}

func (b *mbBlocking) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "musicbrainz.org" || r.URL.Host == "coverartarchive.org" {
		select {
		case b.entered <- struct{}{}:
		default:
		}
		select {
		case <-b.release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	return b.inner.RoundTrip(r)
}

// #16: the migration revokes every operation of the built-in adapter: a
// network call blocked during the migration, an operation waiting for its
// turn, a held persistence context and an image being fetched; none stores
// anything afterwards, the replaced adapter refuses new work, and the new
// adapter has no network access before its own consent.
func TestMusicBrainzMigrationRevokesOperations(t *testing.T) {
	key := officialTestKey(t)
	c, _ := testCatalog(t)
	ctx := context.Background()
	h, token := handlerFor(t, c, "video,music")
	legacy := mbSlot(t, c).(*musicBrainzProvider)
	source := &mbFakeSource{}
	block := &mbBlocking{inner: source, entered: make(chan struct{}, 4), release: make(chan struct{})}
	legacy.client.Transport = block
	works := func() int {
		var n int
		if err := c.db.QueryRow(`SELECT COUNT(*) FROM works WHERE kind='music'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	images := func() int {
		var n int
		if err := c.db.QueryRow(`SELECT COUNT(*) FROM provider_cache WHERE provider='musicbrainz' AND key LIKE 'visual-image:%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	beforeWorks, beforeImages := works(), images()

	// A detailed result that would be stored with its own lease.
	held, done, err := beginProvider(ctx, legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	details := make(chan error, 1)
	go func() {
		md, e := legacy.Details(held, "", MetadataSelection{Kind: "music", ID: mbFixtureRelease})
		if e == nil {
			_, e = c.rememberWork(held, "music", md, true)
		}
		details <- e
	}()
	select {
	case <-block.entered:
	case <-time.After(15 * time.Second):
		t.Fatal("network call did not start")
	}
	// An operation waiting for its turn behind it.
	waiting := make(chan error, 1)
	go func() {
		_, e := mbSearch(legacy)
		waiting <- e
	}()
	// An image fetch through the shared image cache, also blocked.
	image := make(chan error, 1)
	go func() {
		_, e := c.visualImage(ctx, legacy, mbFixtureRelease)
		image <- e
	}()
	time.Sleep(100 * time.Millisecond)

	pack := mbRelease(t, key, mb.FirstGenericRelease)
	if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	close(block.release)
	for name, ch := range map[string]chan error{"blocked call": details, "waiting operation": waiting, "image": image} {
		select {
		case e := <-ch:
			if e == nil {
				t.Fatal(name, "succeeded after the migration")
			}
		case <-time.After(20 * time.Second):
			t.Fatal(name, "stuck")
		}
	}
	if !errors.Is(context.Cause(held), errProviderReplaced) {
		t.Fatal("held lease not revoked", context.Cause(held))
	}
	if _, err = providerCommit(held); err == nil {
		t.Fatal("old persistence context accepted")
	}
	if works() != beforeWorks || images() != beforeImages {
		t.Fatal("late result stored after the migration")
	}
	// The replaced adapter refuses new work, including a new lease.
	if _, _, err = beginProvider(ctx, legacy); err == nil {
		t.Fatal("replaced adapter accepted a new operation")
	}
	if _, err = mbSearch(legacy); err == nil {
		t.Fatal("replaced adapter still serves")
	}
	// The new adapter waits for its own consent: no request is sent.
	ported := mbSlot(t, c).(*genericProvider)
	ported.client.Transport = source
	source.take()
	if _, err = mbSearch(ported); !errors.Is(err, errProviderAccessDenied) || len(source.take()) != 0 {
		t.Fatal("new adapter consulted before consent", err)
	}
}

// #17: album covers stored before the migration stay available: converted
// to the package's references in the installation's transaction, served
// after a restart, with or without a cached image (the cached one even
// before consent), a chosen image kept, and another provider's data intact.
// A refused installation converts nothing.
func TestMusicBrainzMigrationKeepsStoredCovers(t *testing.T) {
	key := officialTestKey(t)
	c, dir := testCatalog(t)
	ctx := context.Background()
	h, token := handlerFor(t, c, "video,music")
	legacy := mbSlot(t, c).(*musicBrainzProvider)
	source := &mbFakeSource{}
	legacy.client.Transport = source
	remember := func(release string) (string, string) {
		md, err := legacy.Details(ctx, "", MetadataSelection{Kind: "music", ID: release})
		if err != nil || md.ArtworkRef == "" {
			t.Fatal("legacy details", release, err)
		}
		id, err := c.rememberWork(ctx, "music", md, true)
		if err != nil {
			t.Fatal(err)
		}
		return id, md.ArtworkRef
	}
	cached, cachedRef := remember(mbFixtureRelease)
	uncached, uncachedRef := remember(mbFixtureRelease2)
	// The first cover is in the image cache, the second is not.
	if w := call(t, h, "GET", "/api/v1/discovery/works/"+cached+"/poster", token, nil); w.Code != 200 {
		t.Fatal("cached cover", w.Code)
	}
	cachedBytes := call(t, h, "GET", "/api/v1/discovery/works/"+cached+"/poster", token, nil).Body.Bytes()
	// A chosen image stored for the uncached work. The music family offers no
	// poster choice (posterKind), so it is written as the shared storage keeps
	// it: the migration must leave it as it is.
	if _, err := c.db.Exec(`INSERT INTO custom_artwork(id,data) VALUES('choix-essai',?)`, testPicture()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Exec(`INSERT INTO poster_choices(target,kind,image_id,source) VALUES(?,'music','choix-essai','upload')`, "work:"+uncached); err != nil {
		t.Fatal(err)
	}
	choice := func(c *catalog) string {
		var s string
		if err := c.db.QueryRow(`SELECT p.kind||p.image_id||p.source||hex(a.data) FROM poster_choices p JOIN custom_artwork a ON a.id=p.image_id WHERE p.target=?`, "work:"+uncached).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	chosenBefore := choice(c)
	// Another provider's work with a reference of the same shape.
	other, err := c.rememberWork(ctx, "music", Metadata{Title: "Autre", Provider: "autre", ProviderID: "x1", ArtworkRef: cachedRef}, true)
	if err != nil {
		t.Fatal(err)
	}
	ref := func(c *catalog, id string) string {
		var r string
		if err := c.db.QueryRow(`SELECT artwork_ref FROM works WHERE id=?`, id).Scan(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}

	// A refused installation (stale expected state) converts nothing.
	pack := mbRelease(t, key, mb.FirstGenericRelease)
	if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", pack.Archive, pack.Checksum, "stale"); w.Code != 409 {
		t.Fatal("stale installation", w.Code, w.Body.String())
	}
	if ref(c, cached) != cachedRef || ref(c, uncached) != uncachedRef {
		t.Fatal("refused installation changed references")
	}

	if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if ref(c, cached) != "visual:release/"+cachedRef || ref(c, uncached) != "visual:release/"+uncachedRef || ref(c, other) != cachedRef {
		t.Fatal("references not converted as declared", ref(c, cached), ref(c, uncached), ref(c, other))
	}
	// The cached cover is served from its converted cache entry, before any
	// consent and without a request.
	source.take()
	if w := call(t, h, "GET", "/api/v1/discovery/works/"+cached+"/poster", token, nil); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), cachedBytes) || len(source.take()) != 0 {
		t.Fatal("cached cover lost", w.Code)
	}

	// After a restart, with consent, without cache: the package serves it.
	c = reopenCatalog(t, c, dir)
	h, token = handlerFor(t, c, "video,music")
	ported := mbSlot(t, c).(*genericProvider)
	ported.client.Transport = source
	grantAccess(t, ported, true)
	if _, err = c.db.Exec(`DELETE FROM provider_cache WHERE provider='musicbrainz'`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{cached, uncached} {
		if w := call(t, h, "GET", "/api/v1/discovery/works/"+id, token, nil); w.Code != 200 {
			t.Fatal("work", w.Code)
		}
	}
	if w := call(t, h, "GET", "/api/v1/discovery/works/"+cached+"/poster", token, nil); w.Code != 200 {
		t.Fatal("cover without cache", w.Code, w.Body.String())
	}
	// automatic=1 asks for the provider's cover: the chosen image would
	// otherwise be served in its place.
	source.take()
	if w := call(t, h, "GET", "/api/v1/discovery/works/"+uncached+"/poster?automatic=1", token, nil); w.Code != 200 || len(source.take()) == 0 {
		t.Fatal("uncached cover", w.Code, w.Body.String())
	}
	if choice(c) != chosenBefore {
		t.Fatal("chosen image changed")
	}
	var data string
	if err = c.db.QueryRow(`SELECT data FROM works WHERE id=?`, other).Scan(&data); err != nil {
		t.Fatal(err)
	}
	var m Metadata
	if json.Unmarshal([]byte(data), &m) != nil || m.Title != "Autre" {
		t.Fatal("other provider's work changed")
	}
}

// The music-results component says it is no longer used by MusicBrainz after
// the migration; it stays installed, selected and active.
func TestMusicResultsSlotReportsUnusedAfterMigration(t *testing.T) {
	key := officialTestKey(t)
	c, _ := testCatalog(t)
	h, token := handlerFor(t, c, "video,music")
	unused := func() string {
		w := call(t, h, "GET", "/api/v1/recognition-packages", token, nil)
		var body struct {
			Presentations map[string]extensionSlot `json:"presentations"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return body.Presentations["music-results"].Unused
	}
	if unused() != "" {
		t.Fatal("component reported unused before the migration")
	}
	before, active := musicResultsChoice(t, c)
	pack := mbRelease(t, key, mb.FirstGenericRelease)
	if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if got := unused(); got == "" {
		t.Fatal("component not reported unused after the migration")
	}
	if id, on := musicResultsChoice(t, c); id != before || on != active {
		t.Fatal("component changed by the migration", id, on)
	}
	// Static presentations are not modified by a catalogue's state.
	if extensionSlots["music-results"].Unused != "" {
		t.Fatal("shared presentation modified")
	}
}
