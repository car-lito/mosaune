package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/modules"
	f "mosaune/extensionkit/packageformat"
	mb "mosaune/extensionkit/providers/musicbrainz"
	"mosaune/extensionkit/registry"
	"os"
	"strings"
	"testing"
)

// mbRelease is the archive produced by the packaging tool's own function
// (cmd/package-provider -provider musicbrainz), signed with key.
func mbRelease(t *testing.T, key ed25519.PrivateKey, release string) f.Package {
	t.Helper()
	code, err := os.ReadFile("../extension-kit/providers/musicbrainz/module-" + release + ".wasm")
	if err != nil {
		t.Fatal("build the MusicBrainz modules first (node scripts/project.mjs check)", err)
	}
	raw, err := mb.Release(release, code, key)
	if err != nil {
		t.Fatal(err)
	}
	pack, _, err := f.ParseSigned(raw, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}, version, mb.PackageProfile)
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func mbSlot(t *testing.T, c *catalog) MetadataProvider {
	t.Helper()
	p := c.provider("musicbrainz")
	if p == nil {
		t.Fatal("MusicBrainz slot missing")
	}
	return p
}

// mbStored reports the stored MusicBrainz package and the owner of its module.
func mbStored(t *testing.T, c *catalog) (bool, bool) {
	t.Helper()
	var pack, module bool
	if err := c.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM provider_packages WHERE id='musicbrainz'), EXISTS(SELECT 1 FROM provider_modules WHERE module=?)`, mb.ModuleID).Scan(&pack, &module); err != nil {
		t.Fatal(err)
	}
	return pack, module
}

// musicResultsChoice is the music-results component chosen in Musique and
// whether it is active.
func musicResultsChoice(t *testing.T, c *catalog) (string, bool) {
	t.Helper()
	var id string
	err := c.db.QueryRow(`SELECT id FROM recognition_selection WHERE kind='music-results'`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	s, err := (registry.SQLStore{DB: c.db}).Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := registryEntryFor(s, id)
	return id, ok && entry.Enabled
}

func mbSearch(p MetadataProvider) ([]MetadataCandidate, error) {
	return p.(interface {
		Search(context.Context, string, MetadataQuery) ([]MetadataCandidate, error)
	}).Search(context.Background(), "", MetadataQuery{Kind: "music", Title: "Essai"})
}

func reopenCatalog(t *testing.T, c *catalog, dir string) *catalog {
	t.Helper()
	c.close()
	next, err := openCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { next.close() })
	return next
}

// E3 lot 2c step 3 (#3): the official migration of MusicBrainz is an explicit
// installation of its signed package on the existing slot. The slot changes
// adapter, keeps the music-results choice untouched, waits for the network
// consent, survives a restart; after a removal nothing is served (the
// built-in adapter never comes back), and a reinstallation starts paused
// without consent.
func TestMusicBrainzOfficialMigration(t *testing.T) {
	key := officialTestKey(t)
	c, dir := testCatalog(t)
	ctx := context.Background()
	h, token := handlerFor(t, c, "video,music")
	legacy, ok := mbSlot(t, c).(*musicBrainzProvider)
	if !ok {
		t.Fatal("fresh catalogue not on the built-in adapter")
	}
	official, active := musicResultsChoice(t, c)
	if want, _ := recognitionID("music-results"); official != want || !active {
		t.Fatal("fresh catalogue without the supplied music-results component", official, active)
	}
	// Before the migration: a built-in adapter, no package.
	w := call(t, h, "GET", "/api/v1/provider-packages/musicbrainz", token, nil)
	var before providerPackageState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &before) != nil || !before.Builtin || before.Package != nil {
		t.Fatal("state before migration", w.Code, w.Body.String())
	}
	next := mbRelease(t, key, mb.FirstGenericRelease)

	// The preview announces the network service and that consent is needed.
	w = uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/preview", next.Archive, next.Checksum, "")
	var preview struct {
		ConsentNeeded    bool                   `json:"consentNeeded"`
		PreviousChecksum string                 `json:"previousChecksum"`
		Services         []extensionServiceView `json:"services"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || !preview.ConsentNeeded || preview.PreviousChecksum != "" || len(preview.Services) != 1 || preview.Services[0].Name != f.HTTPService {
		t.Fatal("preview", w.Code, w.Body.String())
	}
	if pack, module := mbStored(t, c); pack || module {
		t.Fatal("preview stored something")
	}
	if w = uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", next.Archive, next.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	ported, ok := mbSlot(t, c).(*genericProvider)
	if !ok {
		t.Fatal("slot not recomposed on the generic adapter")
	}
	// The built-in adapter is stopped and serves nothing more.
	if !legacy.stopped() {
		t.Fatal("replaced adapter still running")
	}
	if _, err := mbSearch(legacy); !errors.Is(err, errProviderReplaced) {
		t.Fatal("replaced adapter still serves", err)
	}
	state, err := ported.packageState(ctx)
	if err != nil || state.Package == nil || state.Package.Manifest.Descriptor.Version != mb.FirstGenericRelease || state.PreviousVersion != "" || state.Builtin || !providerEnabled(ported) {
		t.Fatal("migrated state", state, err)
	}
	// The music-results choice is untouched.
	if id, on := musicResultsChoice(t, c); id != official || !on {
		t.Fatal("music-results choice changed", id, on)
	}
	// The host's fixed grant is not a consent: refused before any request.
	source := &mbFakeSource{}
	ported.client.Transport = source
	if access := ported.ServiceAccess(); access.allows(mustRead(t, access)) || providerAvailable(ported) {
		t.Fatal("network access granted implicitly")
	}
	if _, err = mbSearch(ported); !errors.Is(err, errProviderAccessDenied) || len(source.take()) != 0 {
		t.Fatal("search without consent", err)
	}
	grantAccess(t, ported, true)
	if got, err := mbSearch(ported); err != nil || len(got) == 0 {
		t.Fatal("search after consent", got, err)
	}
	if sent := strings.Join(source.take(), " "); !strings.Contains(sent, "musicbrainz.org/ws/2/") {
		t.Fatal("declared source not used", sent)
	}

	// Restart: the stored package decides the adapter; choices are kept.
	c = reopenCatalog(t, c, dir)
	reopened, ok := mbSlot(t, c).(*genericProvider)
	if !ok || !providerAvailable(reopened) || reopened.loadedChecksum() != next.Checksum {
		t.Fatal("restart lost the migration")
	}

	// Removal: nothing is served, even after a restart; the built-in adapter
	// and the music-results component do not take over.
	h, token = handlerFor(t, c, "video,music")
	if w = call(t, h, "DELETE", "/api/v1/provider-packages/musicbrainz", token, map[string]string{"checksum": next.Checksum}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	assertEmptySlot := func(c *catalog) {
		t.Helper()
		empty, ok := mbSlot(t, c).(*genericProvider)
		if !ok || providerAvailable(empty) || empty.loadedChecksum() != "" {
			t.Fatal("removed package replaced by another adapter")
		}
		empty.client.Transport = source
		if _, err := mbSearch(empty); err == nil || len(source.take()) != 0 {
			t.Fatal("removed provider still consulted", err)
		}
	}
	assertEmptySlot(c)
	c = reopenCatalog(t, c, dir)
	assertEmptySlot(c)

	// Reinstallation: paused, without consent, until the administrator acts.
	h, token = handlerFor(t, c, "video,music")
	if w = uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", next.Archive, next.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	again := mbSlot(t, c).(*genericProvider)
	if providerEnabled(again) || again.ServiceAccess().allows(mustRead(t, again.ServiceAccess())) {
		t.Fatal("reinstallation started active or with consent")
	}
}

// Choices of the existing installation decide the migration: a replacement
// music-results component is never bypassed; a paused or removed component
// gives a paused module; safe mode and a stale preview refuse it.
func TestMusicBrainzMigrationKeepsChoices(t *testing.T) {
	key := officialTestKey(t)
	next := mbRelease(t, key, mb.FirstGenericRelease)
	install := func(t *testing.T, c *catalog) (int, string) {
		t.Helper()
		h, token := handlerFor(t, c, "video,music")
		w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", next.Archive, next.Checksum, "")
		return w.Code, w.Body.String()
	}
	unchanged := func(t *testing.T, c *catalog) {
		t.Helper()
		if _, ok := mbSlot(t, c).(*musicBrainzProvider); !ok {
			t.Fatal("slot changed adapter")
		}
		if pack, module := mbStored(t, c); pack || module {
			t.Fatal("refused package stored")
		}
	}

	t.Run("replacement component", func(t *testing.T) {
		c, _ := testCatalog(t)
		h, token := handlerFor(t, c, "video,music")
		// A preview shown with the supplied component...
		if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/preview", next.Archive, next.Checksum, ""); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		// ...then the administrator chooses a replacement.
		desc, code, err := modules.Lookup("music-results")
		if err != nil {
			t.Fatal(err)
		}
		desc.ID = "org.example.music-results"
		raw, err := f.CreateExecutable(f.ExecutableManifest{Schema: 2, Name: "Replacement", Publisher: "Fixture", MinCore: "0.0.55", Module: desc, Contributions: []f.Contribution{{Role: "metadata.music-results.v1", Target: "music"}}}, code)
		if err != nil {
			t.Fatal(err)
		}
		pack, err := f.ParseExecutable(raw, version)
		if err != nil {
			t.Fatal(err)
		}
		installRecognitionExample(t, c, raw, pack)
		for _, op := range []string{"enable", "select"} {
			if err = moduleProviderChange(t, c, desc.ID, op); err != nil {
				t.Fatal(err)
			}
		}
		// The write transaction rechecks the choice, after a package read while
		// the supplied component was chosen: refused, nothing written.
		legacy := mbSlot(t, c).(*musicBrainzProvider)
		if err = legacy.installPackage(context.Background(), next, "", false); !errors.Is(err, errMusicResultsReplaced) {
			t.Fatal("replacement bypassed at write time", err)
		}
		// Routes refuse it from the package check on.
		if status, body := install(t, c); status != 400 || !strings.Contains(body, "Albums et artistes") {
			t.Fatal("replacement bypassed", status, body)
		}
		if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/preview", next.Archive, next.Checksum, ""); w.Code != 400 {
			t.Fatal("preview with a replacement", w.Code, w.Body.String())
		}
		if legacy.stopped() {
			t.Fatal("refused installation stopped the adapter")
		}
		unchanged(t, c)
		if id, on := musicResultsChoice(t, c); id != desc.ID || !on {
			t.Fatal("replacement choice changed", id, on)
		}
		// The built-in adapter keeps using the replacement.
		lease, done, err := beginProvider(context.Background(), mbSlot(t, c))
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		if lease.Value(providerModuleLeaseKey{}).(*providerModuleLease).descriptor.ID != desc.ID {
			t.Fatal("replacement not used any more")
		}
	})

	for _, tc := range []struct{ name, op string }{{"paused component", "disable"}, {"removed component", "remove"}} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := testCatalog(t)
			official, _ := recognitionID("music-results")
			if err := moduleProviderChange(t, c, official, tc.op); err != nil {
				t.Fatal(err)
			}
			beforeID, beforeOn := musicResultsChoice(t, c)
			if status, body := install(t, c); status != 201 {
				t.Fatal(status, body)
			}
			ported, ok := mbSlot(t, c).(*genericProvider)
			if !ok || providerEnabled(ported) || providerAvailable(ported) {
				t.Fatal("migration reactivated MusicBrainz")
			}
			if id, on := musicResultsChoice(t, c); id != beforeID || on != beforeOn {
				t.Fatal("music-results choice changed", id, on)
			}
		})
	}

	t.Run("safe mode", func(t *testing.T) {
		c, _ := testCatalog(t)
		c.extensionSafeMode = true
		if status, body := install(t, c); status != 409 {
			t.Fatal("installed in safe mode", status, body)
		}
		unchanged(t, c)
	})

	t.Run("no rollback or removal before migration", func(t *testing.T) {
		c, _ := testCatalog(t)
		h, token := handlerFor(t, c, "video,music")
		if w := call(t, h, "POST", "/api/v1/provider-packages/musicbrainz/rollback", token, map[string]string{"checksum": "", "previousChecksum": ""}); w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
		if w := call(t, h, "DELETE", "/api/v1/provider-packages/musicbrainz", token, map[string]string{"checksum": ""}); w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
		unchanged(t, c)
	})
}

// Only the official package of this slot is accepted: an unofficial key, the
// test identity, the TMDB package, and the new-provider route are refused,
// without writing anything.
func TestMusicBrainzSlotRefusesOtherPackages(t *testing.T) {
	key := officialTestKey(t)
	c, _ := testCatalog(t)
	h, token := handlerFor(t, c, "video,music")
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	code, err := os.ReadFile("../extension-kit/providers/musicbrainz/module-1.0.0.wasm")
	if err != nil {
		t.Fatal(err)
	}
	unofficial, err := mb.Release(mb.FirstGenericRelease, code, other)
	if err != nil {
		t.Fatal(err)
	}
	// The module of the test identity, signed by the official key.
	m := mb.GenericManifest("0.1.0")
	m.Provider.ID, m.Descriptor.ID = "musicbrainz-essai", "org.essai.musicbrainz"
	essaiCode, err := os.ReadFile("../extension-kit/providers/musicbrainz/module-essai.wasm")
	if err != nil {
		t.Fatal(err)
	}
	essai, err := f.CreateWith(m, essaiCode, key, f.ValidateGeneric)
	if err != nil {
		t.Fatal(err)
	}
	tmdb := tmdbRelease(t, key, "0.9.0")
	official := mbRelease(t, key, mb.FirstGenericRelease)
	for name, raw := range map[string][]byte{"unofficial key": unofficial, "test identity": essai, "TMDB package": tmdb.Archive} {
		for _, action := range []string{"preview", "install"} {
			if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/"+action, raw, "x", ""); w.Code != 400 {
				t.Fatal(name, action, w.Code, w.Body.String())
			}
		}
	}
	// The MusicBrainz package is not a TMDB release, nor a new provider.
	if w := uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/preview", official.Archive, official.Checksum, ""); w.Code != 400 {
		t.Fatal("TMDB slot accepted MusicBrainz", w.Code, w.Body.String())
	}
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", official.Archive, official.Checksum, ""); w.Code < 400 {
		t.Fatal("new-provider route accepted MusicBrainz", w.Code, w.Body.String())
	}
	if _, ok := mbSlot(t, c).(*musicBrainzProvider); !ok {
		t.Fatal("slot changed adapter")
	}
	if pack, module := mbStored(t, c); pack || module {
		t.Fatal("refused package stored")
	}
}
