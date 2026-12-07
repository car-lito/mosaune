package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/packageformat"
	mb "mosaune/extensionkit/providers/musicbrainz"
	"mosaune/extensionkit/providers/official"
	"mosaune/extensionkit/providers/tmdb"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The officially signed releases supplied with Mosaune (E3, Refs #3). These
// tests use the real archives and the official public key only: no test key.

type officialExpectation struct {
	path, provider, module, release string
}

var officialExpected = []officialExpectation{
	{"packages/tmdb-0.9.0.mosaune.zip", tmdb.ProviderID, tmdb.ModuleID, "0.9.0"},
	{"packages/musicbrainz-1.0.0.mosaune.zip", mb.ProviderID, mb.ModuleID, mb.FirstGenericRelease},
}

func findOfficialRelease(t *testing.T, path string) officialRelease {
	t.Helper()
	for _, r := range officialReleases() {
		if r.path == path {
			return r
		}
	}
	t.Fatal("official release missing", path)
	return officialRelease{}
}

// downloadBundled fetches a package through the bundled repository route, as
// the interface does before its preview.
func downloadBundled(t *testing.T, h http.Handler, token string, entry repositoryEntry) ([]byte, string) {
	t.Helper()
	w := call(t, h, "POST", "/api/v1/extension-repositories/"+bundledRepositoryID+"/package", token, map[string]string{"id": entry.ID, "version": entry.Version, "sha256": entry.SHA256})
	if w.Code != 200 {
		t.Fatal("download", entry.Path, w.Code, w.Body.String())
	}
	return w.Body.Bytes(), w.Header().Get("X-Mosaune-Package-Provider")
}

func bundledEntry(t *testing.T, path string) repositoryEntry {
	t.Helper()
	for _, e := range bundledRepository().Index.Packages {
		if e.Path == path {
			return e
		}
	}
	t.Fatal("not offered by the bundled repository", path)
	return repositoryEntry{}
}

func TestOfficialReleasesSignedAndOffered(t *testing.T) {
	c, _ := testCatalog(t)
	h, token := handlerFor(t, c, "video,music")
	for _, want := range officialExpected {
		r := findOfficialRelease(t, want.path)
		p, err := r.parse()
		if err != nil {
			t.Fatal(want.path, err)
		}
		d := p.Manifest.Descriptor
		if d.ID != want.module || d.Version != want.release || p.Manifest.Adapter != packageformat.GenericAdapter {
			t.Fatal("identity", want.path, d.ID, d.Version, p.Manifest.Adapter)
		}
		// The module itself announces the same version and provider.
		if err = official.StartupCheck(d, p.Code, want.provider); err != nil {
			t.Fatal("startup", want.path, err)
		}
		// One altered byte breaks the official signature.
		altered := bytes.Clone(r.raw)
		altered[len(altered)/2] ^= 0xff
		if _, err = (officialRelease{path: r.path, raw: altered, profile: r.profile}).parse(); err == nil {
			t.Fatal("altered archive accepted", want.path)
		}
		// Offered by the bundled repository, with the archive's own hash, and
		// served unchanged to the slot's provider.
		entry := bundledEntry(t, want.path)
		if entry.Kind != "provider" || entry.ID != want.module || entry.Version != want.release || entry.SHA256 != packageformat.Hash(r.raw) {
			t.Fatal("repository entry", entry)
		}
		raw, provider := downloadBundled(t, h, token, entry)
		if !bytes.Equal(raw, r.raw) || provider != want.provider {
			t.Fatal("download", want.path, provider)
		}
	}
	// The public example archive carries them too, with matching entries.
	archive, err := bundledRepositoryArchive()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range officialExpected {
		if !bytes.Contains(archive, []byte(want.path)) {
			t.Fatal("example repository archive without", want.path)
		}
	}
}

// Supplying the releases changes no installation: TMDB stays on 0.8.0 and
// MusicBrainz on its built-in adapter, including after a restart.
func TestOfficialReleasesNotInstalledAutomatically(t *testing.T) {
	c, dir := testCatalog(t)
	check := func(c *catalog) {
		t.Helper()
		if _, ok := tmdbSlot(t, c).(*tmdbProvider); !ok || installedTMDB(t, c).Manifest.Descriptor.Version != "0.8.0" {
			t.Fatal("TMDB changed without an administrator action")
		}
		if _, ok := mbSlot(t, c).(*musicBrainzProvider); !ok {
			t.Fatal("MusicBrainz changed without an administrator action")
		}
		if pack, module := mbStored(t, c); pack || module {
			t.Fatal("MusicBrainz package stored without an administrator action")
		}
	}
	check(c)
	c = reopenCatalog(t, c, dir)
	check(c)
}

// previewFacts is what the provider package screens render (#19).
type previewFacts struct {
	PreviousVersion    string   `json:"previousVersion"`
	ConsentNeeded      bool     `json:"consentNeeded"`
	ActiveAfterInstall *bool    `json:"activeAfterInstall"`
	PendingSources     []string `json:"pendingSources"`
}

// checkPreviewFacts compares a real preview response with the case the web
// test renders (web/src/provider-package-previews.json).
func checkPreviewFacts(t *testing.T, name string, body []byte) previewFacts {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "web", "src", "provider-package-previews.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases map[string]previewFacts `json:"cases"`
	}
	var got previewFacts
	if err = json.Unmarshal(raw, &fixture); err != nil || json.Unmarshal(body, &got) != nil {
		t.Fatal("preview facts", err, string(body))
	}
	want, ok := fixture.Cases[name]
	if !ok || got.ActiveAfterInstall == nil || want.ActiveAfterInstall == nil || got.PreviousVersion != want.PreviousVersion || got.ConsentNeeded != want.ConsentNeeded || *got.ActiveAfterInstall != *want.ActiveAfterInstall || !slices.Equal(got.PendingSources, want.PendingSources) {
		t.Fatalf("preview %s: got %s, rendered case %+v", name, body, want)
	}
	return got
}

// The administrator's journey with the real archives: download from the
// bundled repository, preview, install. Choices, key and language are kept,
// network access waits for consent, the result survives a restart, and TMDB
// can be restored to 0.8.0.
func TestOfficialReleasesMigrateExplicitly(t *testing.T) {
	c, dir := testCatalog(t)
	ctx := context.Background()
	h, token := handlerFor(t, c, "video,music")
	if w := call(t, h, "PUT", "/api/v1/extensions/mosaune.tmdb-search/configuration", token, map[string]any{"values": map[string]string{"apiToken": tmdbFakeSecret, "language": "en-US"}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	old := installedTMDB(t, c)
	choice, active := musicResultsChoice(t, c)

	install := func(entry repositoryEntry, provider, previous, rendered string) packageformat.Package {
		t.Helper()
		raw, _ := downloadBundled(t, h, token, entry)
		w := uploadArchive(t, h, token, "/api/v1/provider-packages/"+provider+"/preview", raw, "", previous)
		var preview struct {
			ConsentNeeded bool                  `json:"consentNeeded"`
			Package       packageformat.Package `json:"package"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || !preview.ConsentNeeded || preview.Package.Checksum == "" {
			t.Fatal("preview", provider, w.Code, w.Body.String())
		}
		checkPreviewFacts(t, rendered, w.Body.Bytes())
		// The installation confirms the package shown by the preview.
		if w = uploadArchive(t, h, token, "/api/v1/provider-packages/"+provider+"/install", raw, preview.Package.Checksum, previous); w.Code != 201 {
			t.Fatal("install", provider, w.Code, w.Body.String())
		}
		return preview.Package
	}

	nextTMDB := install(bundledEntry(t, officialExpected[0].path), "tmdb", old.Checksum, "update-active")
	ported, ok := tmdbSlot(t, c).(*genericProvider)
	if !ok {
		t.Fatal("TMDB not on the generic adapter")
	}
	state, err := ported.packageState(ctx)
	if err != nil || state.Package.Manifest.Descriptor.Version != "0.9.0" || state.PreviousVersion != "0.8.0" || !providerEnabled(ported) {
		t.Fatal("TMDB state", state, err)
	}
	if secret, _ := ported.ReadCredential(ctx); secret != tmdbFakeSecret {
		t.Fatal("TMDB key lost")
	}
	source := &tmdbFakeSource{}
	ported.client.Transport = source
	if _, err = ported.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Le Film"}); !errors.Is(err, errProviderAccessDenied) || len(source.take()) != 0 {
		t.Fatal("TMDB consulted without consent", err)
	}

	nextMB := install(bundledEntry(t, officialExpected[1].path), "musicbrainz", "", "bundled-migration-active")
	portedMB, ok := mbSlot(t, c).(*genericProvider)
	if !ok || !providerEnabled(portedMB) || providerAvailable(portedMB) {
		t.Fatal("MusicBrainz state after installation")
	}
	if id, on := musicResultsChoice(t, c); id != choice || on != active {
		t.Fatal("music-results choice changed", id, on)
	}
	mbSource := &mbFakeSource{}
	portedMB.client.Transport = mbSource
	if _, err = mbSearch(portedMB); !errors.Is(err, errProviderAccessDenied) || len(mbSource.take()) != 0 {
		t.Fatal("MusicBrainz consulted without consent", err)
	}

	// Restart: the installed releases decide the adapters.
	c = reopenCatalog(t, c, dir)
	if p, ok := tmdbSlot(t, c).(*genericProvider); !ok || p.loadedChecksum() != nextTMDB.Checksum {
		t.Fatal("TMDB migration lost on restart")
	}
	if p, ok := mbSlot(t, c).(*genericProvider); !ok || p.loadedChecksum() != nextMB.Checksum {
		t.Fatal("MusicBrainz migration lost on restart")
	}
	// TMDB restored to 0.8.0 by the administrator, key kept.
	h, token = handlerFor(t, c, "video,music")
	if w := call(t, h, "POST", "/api/v1/provider-packages/tmdb/rollback", token, map[string]string{"checksum": nextTMDB.Checksum, "previousChecksum": old.Checksum}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	back, ok := tmdbSlot(t, c).(*tmdbProvider)
	if !ok || installedTMDB(t, c).Checksum != old.Checksum {
		t.Fatal("TMDB not restored")
	}
	if secret, _ := back.ReadCredential(ctx); secret != tmdbFakeSecret {
		t.Fatal("key lost by the restoration")
	}
}

// With the real MusicBrainz archive, a paused music-results component gives a
// paused module (the other choices are covered with a test key).
func TestOfficialMusicBrainzReleaseKeepsChoices(t *testing.T) {
	entry := bundledEntry(t, officialExpected[1].path)
	t.Run("paused component", func(t *testing.T) {
		c, _ := testCatalog(t)
		h, token := handlerFor(t, c, "video,music")
		supplied, _ := recognitionID("music-results")
		if err := moduleProviderChange(t, c, supplied, "disable"); err != nil {
			t.Fatal(err)
		}
		raw, _ := downloadBundled(t, h, token, entry)
		w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/preview", raw, "", "")
		if w.Code != 200 {
			t.Fatal("preview", w.Code, w.Body.String())
		}
		checkPreviewFacts(t, "bundled-migration-paused", w.Body.Bytes())
		p, err := findOfficialRelease(t, entry.Path).parse()
		if err != nil {
			t.Fatal(err)
		}
		if w := uploadArchive(t, h, token, "/api/v1/provider-packages/musicbrainz/install", raw, p.Checksum, ""); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
		if p, ok := mbSlot(t, c).(*genericProvider); !ok || providerEnabled(p) {
			t.Fatal("paused choice not kept")
		}
		if id, on := musicResultsChoice(t, c); id != supplied || on {
			t.Fatal("music-results choice changed", id, on)
		}
	})
}
