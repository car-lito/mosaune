package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/configuration"
	f "mosaune/extensionkit/packageformat"
	bundled "mosaune/extensionkit/providers/tmdb"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// officialTestKey adds a test key to the official keys of approved slots, for
// this test and every catalogue it reopens. Community trust is unchanged.
func officialTestKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	testOfficialTrust = func() []trustedKey {
		return append(officialProviderKeys(), trustedKey{Label: "Clé officielle de test", Key: pub})
	}
	t.Cleanup(func() { testOfficialTrust = nil })
	return key
}

// tmdbRelease is the archive produced by the packaging tool's own function
// (the one cmd/package-provider calls), from the compiled module.
func tmdbRelease(t *testing.T, key ed25519.PrivateKey, release string) f.Package {
	t.Helper()
	code, err := os.ReadFile("../extension-kit/providers/tmdb/module-" + release + ".wasm")
	if err != nil {
		t.Fatal("build the TMDB modules first (node scripts/project.mjs check)", err)
	}
	raw, err := bundled.Release(release, code, key)
	if err != nil {
		t.Fatal(err)
	}
	pack, _, err := f.ParseSigned(raw, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}, version, bundled.PackageProfile)
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func tmdbSlot(t *testing.T, c *catalog) MetadataProvider {
	t.Helper()
	p := c.provider("tmdb")
	if p == nil {
		t.Fatal("TMDB slot missing")
	}
	return p
}

func installedTMDB(t *testing.T, c *catalog) f.Package {
	t.Helper()
	pack, err := tmdbSlot(t, c).(metadataPackageProvider).installedPackage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func grantAccess(t *testing.T, p MetadataProvider, grant bool) {
	t.Helper()
	ctx := context.Background()
	access := p.(MetadataAuthorizationProvider).ServiceAccess()
	state, err := access.read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	granted := state.Requested
	if !grant {
		granted = nil
	}
	if err = access.apply(ctx, authorization.Patch{Revision: &state.Revision, Granted: granted}); err != nil {
		t.Fatal(err)
	}
}

// E3 lot 2b step 3 (#3): the official migration of an existing TMDB
// installation is an explicit update to the metadata.v1 release. The slot
// changes adapter, keeps its choices, settings and key, asks for the new
// network consent, survives a restart, and can be restored to 0.8.0.
func TestTMDBOfficialMigrationAndRollback(t *testing.T) {
	key := officialTestKey(t)
	c, dir := testCatalog(t) // fresh catalogue: 0.8.0 provisioned, consent given
	ctx := context.Background()
	h, token := handlerFor(t, c, "video")
	legacy := tmdbSlot(t, c).(*tmdbProvider)
	old := installedTMDB(t, c)
	if old.Manifest.Descriptor.Version != "0.8.0" || !legacy.ServiceAccess().allows(mustRead(t, legacy.ServiceAccess())) {
		t.Fatal("fresh catalogue not on 0.8.0 with consent")
	}
	// Choices of the existing installation: key and language.
	if w := call(t, h, "PUT", "/api/v1/extensions/mosaune.tmdb-search/configuration", token, map[string]any{"values": map[string]string{"apiToken": tmdbFakeSecret, "language": "en-US"}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	next := tmdbRelease(t, key, "0.9.0")

	// The preview announces the new service and that consent is needed.
	w := uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/preview", next.Archive, next.Checksum, old.Checksum)
	var preview struct {
		ConsentNeeded bool                   `json:"consentNeeded"`
		Services      []extensionServiceView `json:"services"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || !preview.ConsentNeeded || len(preview.Services) != 1 || preview.Services[0].Name != f.HTTPService {
		t.Fatal("preview", w.Code, w.Body.String())
	}
	if w = uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/install", next.Archive, next.Checksum, old.Checksum); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	ported, ok := tmdbSlot(t, c).(*genericProvider)
	if !ok {
		t.Fatal("slot not recomposed on the generic adapter")
	}
	if !legacy.lifecycle().closed {
		t.Fatal("replaced adapter still running")
	}
	state, err := ported.packageState(ctx)
	if err != nil || state.Package.Manifest.Descriptor.Version != "0.9.0" || state.PreviousVersion != "0.8.0" || !providerEnabled(ported) {
		t.Fatal("migrated state", state, err)
	}
	// Same settings and key, same identity, same declared presentation.
	if secret, _ := ported.ReadCredential(ctx); secret != tmdbFakeSecret || ported.ConfigurationOwner() != bundled.ModuleID || ported.Info().AttributionLogo != "/tmdb-logo.svg" {
		t.Fatal("settings or identity lost")
	}
	// The tmdb.api.v1 consent does not cover metadata.http.v1: refused before
	// any network access.
	source := &tmdbFakeSource{}
	ported.client.Transport = source
	access := ported.ServiceAccess()
	if access.allows(mustRead(t, access)) || providerAvailable(ported) {
		t.Fatal("new service granted implicitly")
	}
	if _, err = ported.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Le Film"}); !errors.Is(err, errProviderAccessDenied) || len(source.take()) != 0 {
		t.Fatal("search without consent", err)
	}
	grantAccess(t, ported, true)
	if got, err := ported.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Le Film"}); err != nil || len(got) != 2 {
		t.Fatal("search after consent", got, err)
	}
	if sent := strings.Join(source.take(), " "); !strings.Contains(sent, "language=en-US") || !strings.Contains(sent, tmdbFakeSecret) {
		t.Fatal("kept language or key not used", sent)
	}

	// Consent withdrawn during a call: the call stops, nothing is stored.
	cachedRows := func() int {
		var n int
		if e := c.db.QueryRow("SELECT COUNT(*) FROM provider_cache WHERE provider='tmdb'").Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	before := cachedRows()
	blocking := &blockingTMDB{inner: source, entered: make(chan struct{}, 1), release: make(chan struct{})}
	ported.client.Transport = blocking
	done := make(chan error, 1)
	go func() {
		_, e := ported.Search(ctx, "", MetadataQuery{Kind: "series", Title: "La Série"})
		done <- e
	}()
	select {
	case <-blocking.entered:
	case <-time.After(15 * time.Second):
		t.Fatal("call did not start")
	}
	grantAccess(t, ported, false)
	close(blocking.release)
	select {
	case e := <-done:
		if !errors.Is(e, errProviderAccessDenied) {
			t.Fatal("call kept running after withdrawal", e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("call stuck")
	}
	if cachedRows() != before {
		t.Fatal("late result stored")
	}
	grantAccess(t, ported, true)

	// Restart: the stored package decides the adapter; choices are kept.
	c.close()
	if c, err = openCatalog(dir); err != nil {
		t.Fatal(err)
	}
	defer c.close()
	reopened, ok := tmdbSlot(t, c).(*genericProvider)
	if !ok || !providerAvailable(reopened) || installedTMDB(t, c).Checksum != next.Checksum {
		t.Fatal("restart lost the migration")
	}

	// Restoration of 0.8.0: back on the TMDB adapter, key kept, and the
	// tmdb.v1 consent waits for the administrator again (never re-derived).
	h, token = handlerFor(t, c, "video")
	if w = call(t, h, "POST", "/api/v1/provider-packages/tmdb/rollback", token, map[string]string{"checksum": next.Checksum, "previousChecksum": old.Checksum}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	back, ok := tmdbSlot(t, c).(*tmdbProvider)
	if !ok || installedTMDB(t, c).Checksum != old.Checksum || !reopened.lifecycle().closed {
		t.Fatal("rollback not recomposed")
	}
	if secret, _ := back.ReadCredential(ctx); secret != tmdbFakeSecret {
		t.Fatal("key lost by the rollback")
	}
	if back.ServiceAccess().allows(mustRead(t, back.ServiceAccess())) || providerAvailable(back) {
		t.Fatal("old consent restored implicitly")
	}
	grantAccess(t, back, true)
	if !providerAvailable(back) || !back.extensionStatus()["enabled"] {
		t.Fatal("restored release unavailable", back.extensionStatus())
	}
	// The explicit choice of 0.8.0 survives a restart: no automatic upgrade.
	c.close()
	if c, err = openCatalog(dir); err != nil {
		t.Fatal(err)
	}
	defer c.close()
	if _, ok = tmdbSlot(t, c).(*tmdbProvider); !ok || installedTMDB(t, c).Manifest.Descriptor.Version != "0.8.0" {
		t.Fatal("explicit version choice not kept")
	}
}

// Choices of an existing installation survive the migration: a disabled
// provider, a paused module, a refused consent; a removed package is never
// reinstalled, and a reinstallation starts paused without consent.
func TestTMDBMigrationKeepsChoices(t *testing.T) {
	key := officialTestKey(t)
	next := tmdbRelease(t, key, "0.9.0")
	ctx := context.Background()
	migrate := func(t *testing.T, c *catalog) *genericProvider {
		t.Helper()
		h, token := handlerFor(t, c, "video")
		if w := uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/install", next.Archive, next.Checksum, installedTMDB(t, c).Checksum); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
		return tmdbSlot(t, c).(*genericProvider)
	}
	reopen := func(t *testing.T, c *catalog, dir string) *catalog {
		t.Helper()
		c.close()
		next, err := openCatalog(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { next.close() })
		return next
	}

	t.Run("disabled provider", func(t *testing.T) {
		c, dir := testCatalog(t)
		if err := tmdbSlot(t, c).(*tmdbProvider).setProviderEnabled(ctx, false); err != nil {
			t.Fatal(err)
		}
		if p := migrate(t, c); providerEnabled(p) {
			t.Fatal("disabled provider enabled by the migration")
		}
		c = reopen(t, c, dir)
		p := tmdbSlot(t, c).(*genericProvider)
		if providerEnabled(p) {
			t.Fatal("disabled provider enabled after restart")
		}
		// The single switch of the generic adapter is explicit and durable.
		if err := p.setProviderEnabled(ctx, true); err != nil {
			t.Fatal(err)
		}
		c = reopen(t, c, dir)
		if !providerEnabled(tmdbSlot(t, c)) {
			t.Fatal("explicit activation lost")
		}
	})
	t.Run("paused module", func(t *testing.T) {
		c, dir := testCatalog(t)
		if err := tmdbSlot(t, c).(*tmdbProvider).setExtension(ctx, false); err != nil {
			t.Fatal(err)
		}
		if p := migrate(t, c); providerEnabled(p) {
			t.Fatal("paused module activated by the migration")
		}
		if providerEnabled(tmdbSlot(t, reopen(t, c, dir))) {
			t.Fatal("paused module activated after restart")
		}
	})
	t.Run("refused consent", func(t *testing.T) {
		c, _ := testCatalog(t)
		grantAccess(t, tmdbSlot(t, c), false)
		p := migrate(t, c)
		if p.ServiceAccess().allows(mustRead(t, p.ServiceAccess())) {
			t.Fatal("refused consent turned into a grant")
		}
	})
	t.Run("removed package", func(t *testing.T) {
		c, dir := testCatalog(t)
		legacy := tmdbSlot(t, c).(*tmdbProvider)
		if err := legacy.removePackage(ctx, installedTMDB(t, c).Checksum); err != nil {
			t.Fatal(err)
		}
		c = reopen(t, c, dir)
		if _, err := tmdbSlot(t, c).(metadataPackageProvider).installedPackage(ctx); err == nil {
			t.Fatal("removed package reinstalled at startup")
		}
		if _, ok := tmdbSlot(t, c).(*tmdbProvider); !ok {
			t.Fatal("empty slot not on its TMDB adapter")
		}
		// An explicit reinstallation of 0.9.0 starts paused and without consent.
		h, token := handlerFor(t, c, "video")
		if w := uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/install", next.Archive, next.Checksum, ""); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
		p := tmdbSlot(t, c).(*genericProvider)
		if providerEnabled(p) || p.ServiceAccess().allows(mustRead(t, p.ServiceAccess())) {
			t.Fatal("reinstallation enabled or granted implicitly")
		}
	})
}

// Only an official signature, the exact official identity and the module
// owned by the slot open the migration; a failed migration changes nothing.
func TestTMDBMigrationRefusals(t *testing.T) {
	key := officialTestKey(t)
	c, _ := testCatalog(t)
	ctx := context.Background()
	h, token := handlerFor(t, c, "video")
	old := installedTMDB(t, c)
	code, err := os.ReadFile("../extension-kit/providers/tmdb/module-0.9.0.wasm")
	if err != nil {
		t.Fatal(err)
	}
	sign := func(m f.Manifest, code []byte, k ed25519.PrivateKey) f.Package {
		t.Helper()
		raw, err := f.CreateWith(m, code, k, func(f.Manifest, string) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		pack, _, err := f.ParseSigned(raw, []ed25519.PublicKey{k.Public().(ed25519.PublicKey)}, version, func(f.Manifest, string) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return pack
	}
	install := func(path string, pack f.Package, previous string) int {
		return uploadArchive(t, h, token, path, pack.Archive, pack.Checksum, previous).Code
	}
	unchanged := func(name string) {
		t.Helper()
		if _, ok := tmdbSlot(t, c).(*tmdbProvider); !ok || installedTMDB(t, c).Checksum != old.Checksum {
			t.Fatal("installation changed after refusal:", name)
		}
	}
	// A community key trusted for generic providers is not an official key.
	_, community, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey {
		return []trustedKey{{Label: "communauté", Key: community.Public().(ed25519.PublicKey)}}
	}
	if code := install("/api/v1/provider-packages/tmdb/install", sign(bundled.GenericManifest("0.9.0"), code, community), old.Checksum); code != 400 {
		t.Fatal("community signature accepted", code)
	}
	unchanged("community signature")
	// Official key, other identity.
	other := bundled.GenericManifest("0.9.0")
	other.Descriptor.ID = "mosaune.autre-module"
	if code := install("/api/v1/provider-packages/tmdb/install", sign(other, code, key), old.Checksum); code != 400 {
		t.Fatal("other official module accepted", code)
	}
	unchanged("other module")
	// The official package through the community route: refused (mosaune.*,
	// reserved provider), whatever the key.
	official := tmdbRelease(t, key, "0.9.0")
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: key.Public().(ed25519.PublicKey)}} }
	if code := install("/api/v1/provider-package-installs/install", official, ""); code == 201 {
		t.Fatal("official package installed as a community provider")
	}
	renamed := bundled.GenericManifest("0.9.0")
	renamed.Descriptor.ID = "org.exemple.tmdb"
	if code := install("/api/v1/provider-package-installs/install", sign(renamed, code, key), ""); code != 409 {
		t.Fatal("community package took the tmdb identity", code)
	}
	unchanged("community route")
	// Module that fails its startup check (announces another identity).
	foreign, err := os.ReadFile("../extension-kit/providers/tmdb/module-essai.wasm")
	if err != nil {
		t.Fatal(err)
	}
	if code := install("/api/v1/provider-packages/tmdb/install", sign(bundled.GenericManifest("0.9.0"), foreign, key), old.Checksum); code != 409 {
		t.Fatal("failing module installed", code)
	}
	unchanged("startup check")
	// Module identity no longer owned by the TMDB slot.
	if _, err = c.db.Exec("UPDATE provider_modules SET provider='autre' WHERE module=?", bundled.ModuleID); err != nil {
		t.Fatal(err)
	}
	if code := install("/api/v1/provider-packages/tmdb/install", official, old.Checksum); code != 409 {
		t.Fatal("module of another provider taken", code)
	}
	unchanged("ownership")
	if _, err = c.db.Exec("UPDATE provider_modules SET provider='tmdb' WHERE module=?", bundled.ModuleID); err != nil {
		t.Fatal(err)
	}
	// Stale expected checksum (concurrent change): refused.
	if code := install("/api/v1/provider-packages/tmdb/install", official, "ancienne"); code != 409 {
		t.Fatal("stale migration accepted", code)
	}
	unchanged("stale checksum")
	_ = ctx
}

// heldBody holds a request after its route resolved what it resolves before
// reading the body, until released (review of 0.0.111, #9).
type heldBody struct {
	io.Reader
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *heldBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.entered); <-b.release })
	return b.Reader.Read(p)
}
func (b *heldBody) Close() error { return nil }

// duringChange sends a request whose body is held while change() replaces
// the slot's adapter, then lets it finish.
func duringChange(t *testing.T, h http.Handler, token, method, path, body string, change func()) *httptest.ResponseRecorder {
	t.Helper()
	return duringChangeWith(t, h, token, method, path, []byte(body), nil, change)
}

func duringChangeWith(t *testing.T, h http.Handler, token, method, path string, body []byte, headers map[string]string, change func()) *httptest.ResponseRecorder {
	t.Helper()
	b := &heldBody{Reader: bytes.NewReader(body), entered: make(chan struct{}), release: make(chan struct{})}
	req := httptest.NewRequest(method, "http://127.0.0.1"+path, b)
	req.Header.Set("X-Mosaune-Token", token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { h.ServeHTTP(w, req); close(done) }()
	select {
	case <-b.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not reach its body")
	}
	change()
	close(b.release)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("request stuck")
	}
	return w
}

// #9: a pause, a module switch or a consent change that started before an
// adapter change applies to the current adapter, or is refused as stale;
// never a success on the replaced one. Both directions, and after restart.
func TestTMDBMutationsAcrossAdapterChange(t *testing.T) {
	key := officialTestKey(t)
	next := tmdbRelease(t, key, "0.9.0")
	c, dir := testCatalog(t)
	h, token := handlerFor(t, c, "video")
	old := installedTMDB(t, c)
	migrate := func() {
		if w := uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/install", next.Archive, next.Checksum, old.Checksum); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	restore := func() {
		if w := call(t, h, "POST", "/api/v1/provider-packages/tmdb/rollback", token, map[string]string{"checksum": next.Checksum, "previousChecksum": old.Checksum}); w.Code != 204 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	// Truthful answer: success means the current adapter has the choice.
	consistent := func(name string, w *httptest.ResponseRecorder, applied func() bool) {
		t.Helper()
		if w.Code >= 200 && w.Code < 300 && !applied() {
			t.Fatalf("%s acknowledged (%d %s) but not applied to the current adapter", name, w.Code, w.Body.String())
		}
		if w.Code >= 300 && w.Code != 404 && w.Code != 409 {
			t.Fatalf("%s: unexpected answer %d %s", name, w.Code, w.Body.String())
		}
	}

	// Review reproduction: pause held across the migration.
	w := duringChange(t, h, token, "PUT", "/api/v1/metadata/providers/tmdb/state", `{"enabled":false}`, migrate)
	consistent("pause across migration", w, func() bool { return !providerEnabled(tmdbSlot(t, c)) })
	if w.Code != 200 {
		t.Fatal("pause not applied to the current adapter", w.Code, w.Body.String())
	}
	// Activation held across the restoration (generic towards TMDB adapter).
	w = duringChange(t, h, token, "PUT", "/api/v1/metadata/providers/tmdb/state", `{"enabled":true}`, restore)
	consistent("activation across restoration", w, func() bool { return providerEnabled(tmdbSlot(t, c)) })
	if _, ok := tmdbSlot(t, c).(*tmdbProvider); !ok || w.Code != 200 {
		t.Fatal("activation lost after restoration", w.Code)
	}
	// Module switch (TMDB adapter only) held across a migration: it reaches
	// the generic adapter, which has no such switch, and is refused.
	w = duringChange(t, h, token, "PUT", "/api/v1/metadata/providers/tmdb/runtime", `{"enabled":false}`, migrate)
	if _, ok := tmdbSlot(t, c).(*genericProvider); w.Code != 404 || !ok {
		t.Fatal("module switch across migration not refused", w.Code, w.Body.String())
	}
	// Consent held across the restoration: the stored owner is the same, the
	// patch names the generic service, which the restored release does not
	// request: refused, and the current adapter is unchanged.
	generic := tmdbSlot(t, c).(*genericProvider)
	grantAccess(t, generic, true)
	state := mustRead(t, generic.ServiceAccess())
	body, _ := json.Marshal(authorization.Patch{Revision: &state.Revision, Granted: nil})
	w = duringChange(t, h, token, "PUT", "/api/v1/extensions/"+bundled.ModuleID+"/authorizations", string(body), restore)
	back := tmdbSlot(t, c).(*tmdbProvider)
	consistent("consent across restoration", w, func() bool { return back.lifecycle().accessDenied })
	// And towards the generic adapter: a withdrawal held across a migration
	// is applied to the current adapter, or refused as stale.
	grantTMDBAccess(t, back)
	state = mustRead(t, back.ServiceAccess())
	body, _ = json.Marshal(authorization.Patch{Revision: &state.Revision, Granted: nil})
	w = duringChange(t, h, token, "PUT", "/api/v1/extensions/"+bundled.ModuleID+"/authorizations", string(body), migrate)
	current := tmdbSlot(t, c).(*genericProvider)
	consistent("withdrawal across migration", w, func() bool { return !providerAvailable(current) })

	// Defence in depth: a replaced adapter refuses every mutation, whatever
	// path still holds it.
	ctx := context.Background()
	if err := back.setProviderEnabled(ctx, false); !errors.Is(err, errProviderReplaced) {
		t.Fatal("state change on a replaced adapter", err)
	}
	if err := back.setExtension(ctx, false); !errors.Is(err, errProviderReplaced) {
		t.Fatal("module switch on a replaced adapter", err)
	}
	if err := back.ServiceAccess().apply(ctx, authorization.Patch{Revision: &state.Revision}); !errors.Is(err, errProviderReplaced) {
		t.Fatal("consent change on a replaced adapter", err)
	}
	if err := generic.setProviderEnabled(ctx, false); !errors.Is(err, errProviderReplaced) {
		t.Fatal("state change on a replaced generic adapter", err)
	}
	// Settings: a binding read before the change is refused as stale.
	binding, ok := c.configurationFor(bundled.ModuleID)
	if !ok {
		t.Fatal("settings binding missing")
	}
	restore()
	if err := binding.write(ctx, configuration.Patch{}); !errors.Is(err, configuration.ErrConflict) {
		t.Fatal("stale settings write accepted", err)
	}

	// The stored state is the one the current adapter shows, after restart.
	want := providerEnabled(tmdbSlot(t, c))
	c.close()
	reopened, err := openCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	if providerEnabled(tmdbSlot(t, reopened)) != want {
		t.Fatal("state after restart differs from the acknowledged one")
	}
}

// #10: an installation, a restoration or a removal that started before an
// adapter change applies to the current adapter, or is refused as stale;
// never a success with the stored package differing from the loaded one.
func TestTMDBPackageCommandsAcrossAdapterChange(t *testing.T) {
	key := officialTestKey(t)
	first, second, third := tmdbRelease(t, key, "0.9.0"), tmdbRelease(t, key, "0.9.1"), tmdbRelease(t, key, "0.9.2")
	c, dir := testCatalog(t)
	h, token := handlerFor(t, c, "video")
	base := installedTMDB(t, c)
	install := func(pack f.Package, previous string) {
		t.Helper()
		if w := uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/install", pack.Archive, pack.Checksum, previous); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	headers := func(pack f.Package, previous string) map[string]string {
		return map[string]string{"X-Mosaune-Package-Checksum": pack.Checksum, "X-Mosaune-Previous-Checksum": previous}
	}
	// The stored package is the one the current adapter runs.
	coherent := func(name string, w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code >= 300 && w.Code != 409 {
			t.Fatalf("%s: unexpected answer %d %s", name, w.Code, w.Body.String())
		}
		stored, err := tmdbSlot(t, c).(metadataPackageProvider).installedPackage(context.Background())
		switch p := tmdbSlot(t, c).(type) {
		case *genericProvider:
			if err != nil || p.loadedChecksum() != stored.Checksum || !servedByGeneric(stored.Manifest) {
				t.Fatalf("%s (%d): stored %s, generic adapter runs %q", name, w.Code, stored.Manifest.Descriptor.Version, p.loadedChecksum())
			}
		case *tmdbProvider:
			if err == nil && servedByGeneric(stored.Manifest) {
				t.Fatalf("%s (%d): generic package stored, TMDB adapter in service", name, w.Code)
			}
		}
	}

	// Review reproduction: 0.9.1 upload held while 0.9.0 migrates the slot.
	w := duringChangeWith(t, h, token, "POST", "/api/v1/provider-packages/tmdb/install", second.Archive, headers(second, first.Checksum), func() { install(first, base.Checksum) })
	coherent("upload across migration", w)
	if w.Code != 201 || tmdbSlot(t, c).(*genericProvider).loadedChecksum() != second.Checksum {
		t.Fatal("upload not applied to the current adapter", w.Code, w.Body.String())
	}
	// Restoration held while a newer release is installed: stale, refused.
	body, _ := json.Marshal(map[string]string{"checksum": second.Checksum, "previousChecksum": first.Checksum})
	w = duringChangeWith(t, h, token, "POST", "/api/v1/provider-packages/tmdb/rollback", body, nil, func() { install(third, second.Checksum) })
	coherent("restoration across update", w)
	if w.Code != 409 || installedTMDB(t, c).Checksum != third.Checksum {
		t.Fatal("stale restoration applied", w.Code)
	}
	// Restart, removal (back to the TMDB adapter, without package), explicit
	// reinstallation of 0.8.0, then a removal held across a migration: it
	// reaches the generic adapter with a stale checksum.
	c.close()
	var err error
	if c, err = openCatalog(dir); err != nil {
		t.Fatal(err)
	}
	defer c.close()
	h, token = handlerFor(t, c, "video")
	coherent("restart", httptest.NewRecorder())
	removeTMDBSlot := func(checksum string) int {
		return call(t, h, "DELETE", "/api/v1/provider-packages/tmdb", token, map[string]string{"checksum": checksum}).Code
	}
	if code := removeTMDBSlot(third.Checksum); code != 204 {
		t.Fatal("removal", code)
	}
	coherent("removal", httptest.NewRecorder())
	install(base, "")
	if _, ok := tmdbSlot(t, c).(*tmdbProvider); !ok {
		t.Fatal("0.8.0 reinstallation not on the TMDB adapter")
	}
	body, _ = json.Marshal(map[string]string{"checksum": base.Checksum})
	w = duringChangeWith(t, h, token, "DELETE", "/api/v1/provider-packages/tmdb", body, nil, func() { install(first, base.Checksum) })
	coherent("removal across migration", w)
	if w.Code != 409 || installedTMDB(t, c).Checksum != first.Checksum {
		t.Fatal("stale removal applied", w.Code)
	}

	// Defence in depth: replaced adapters refuse package commands.
	legacy := newTMDBProvider(c.db)
	legacy.keys = c.officialKeys
	_ = legacy.CloseMetadataProvider()
	ctx := context.Background()
	if err := legacy.installPackage(ctx, second, first.Checksum, false); !errors.Is(err, errProviderReplaced) {
		t.Fatal("install on a replaced TMDB adapter", err)
	}
	if err := legacy.removePackage(ctx, first.Checksum); !errors.Is(err, errProviderReplaced) {
		t.Fatal("removal on a replaced TMDB adapter", err)
	}
	current := tmdbSlot(t, c).(*genericProvider)
	install(second, first.Checksum) // same adapter, newer package
	stale := newTMDBGeneric(c)
	_ = stale.CloseMetadataProvider()
	if err := stale.installPackage(ctx, third, second.Checksum, false); !errors.Is(err, errProviderReplaced) {
		t.Fatal("install on a replaced generic adapter", err)
	}
	if err := stale.removePackage(ctx, second.Checksum); !errors.Is(err, errProviderReplaced) {
		t.Fatal("removal on a replaced generic adapter", err)
	}
	if err := stale.rollbackPackage(ctx, second.Checksum, first.Checksum); !errors.Is(err, errProviderReplaced) {
		t.Fatal("restoration on a replaced generic adapter", err)
	}
	if current.loadedChecksum() != second.Checksum || installedTMDB(t, c).Checksum != second.Checksum {
		t.Fatal("current adapter out of date after an update")
	}
}

// The administrator's journey after the migration, through the routes the
// provider card and its settings call: status, switch, settings and key, new
// network consent, then restoration and the old consent (Refs #3).
func TestTMDBAdminJourneyAfterMigration(t *testing.T) {
	key := officialTestKey(t)
	next := tmdbRelease(t, key, "0.9.0")
	c, _ := testCatalog(t)
	h, token := handlerFor(t, c, "video")
	old := installedTMDB(t, c)
	owner := "/api/v1/extensions/" + bundled.ModuleID
	card := func() providerManagement {
		t.Helper()
		w := call(t, h, "GET", "/api/v1/metadata/provider-management", token, nil)
		var items []providerManagement
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &items) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, item := range items {
			if item.ID == "tmdb" {
				return item
			}
		}
		t.Fatal("TMDB card missing")
		return providerManagement{}
	}
	type settings struct {
		Values                map[string]any         `json:"values"`
		SecretsConfigured     map[string]bool        `json:"secretsConfigured"`
		Services              []extensionServiceView `json:"services"`
		AuthorizationsManaged bool                   `json:"authorizationsManaged"`
	}
	form := func() settings {
		t.Helper()
		w := call(t, h, "GET", owner+"/configuration", token, nil)
		var s settings
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return s
	}
	consent := func() authorization.State {
		t.Helper()
		w := call(t, h, "GET", owner+"/authorizations", token, nil)
		var s authorization.State
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return s
	}
	grant := func() {
		t.Helper()
		s := consent()
		// The generic adapter consents source by source (E3 lot 3): every
		// declared source here.
		var view struct {
			Sources []sourceConsentView `json:"sources"`
		}
		_ = json.Unmarshal(call(t, h, "GET", owner+"/authorizations", token, nil).Body.Bytes(), &view)
		body := map[string]any{"revision": s.Revision, "granted": s.Requested}
		if view.Sources != nil {
			ids := []string{}
			for _, source := range view.Sources {
				ids = append(ids, source.ID)
			}
			body["sources"] = ids
		}
		if w := call(t, h, "PUT", owner+"/authorizations", token, body); w.Code != 204 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if w := call(t, h, "PUT", owner+"/configuration", token, map[string]any{"values": map[string]string{"apiToken": tmdbFakeSecret, "region": "FR"}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := uploadArchive(t, h, token, "/api/v1/provider-packages/tmdb/install", next.Archive, next.Checksum, old.Checksum); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}

	// Card: one switch, packages, settings; access shown as withdrawn.
	item := card()
	if !item.Activation || !item.Packages || item.RuntimeControl || item.ConfigurationOwner != bundled.ModuleID || !item.Enabled || item.Available || item.Runtime["serviceAccess"] || !item.Runtime["installed"] {
		t.Fatalf("card after migration %+v", item)
	}
	// Settings: same form, key and region kept; the access section names the
	// new service, requested and not granted.
	s := form()
	if !s.SecretsConfigured["apiToken"] || s.Values["region"] != "FR" || !s.AuthorizationsManaged || len(s.Services) != 1 || s.Services[0].Name != "metadata.http.v1" {
		t.Fatalf("settings after migration %+v", s)
	}
	if a := consent(); len(a.Requested) != 1 || a.Requested[0].Name != "metadata.http.v1" || len(a.Granted) != 0 {
		t.Fatalf("consent after migration %+v", a)
	}
	grant()
	if item = card(); !item.Available || !item.Runtime["serviceAccess"] {
		t.Fatalf("card after consent %+v", item)
	}
	// Settings change applied to the next consultation.
	if w := call(t, h, "PUT", owner+"/configuration", token, map[string]any{"values": map[string]string{"language": "de-DE"}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	source := &tmdbFakeSource{}
	tmdbSlot(t, c).(*genericProvider).client.Transport = source
	if w := call(t, h, "POST", "/api/v1/shelves", token, map[string]string{"provider": "tmdb", "kind": "films", "shelf": "now_playing"}); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if sent := strings.Join(source.take(), " "); !strings.Contains(sent, "language=de-DE") || !strings.Contains(sent, "region=FR") {
		t.Fatal("settings not used", sent)
	}
	// Switch off and on; the module switch of the TMDB adapter is absent.
	for _, enabled := range []bool{false, true} {
		if w := call(t, h, "PUT", "/api/v1/metadata/providers/tmdb/state", token, map[string]bool{"enabled": enabled}); w.Code != 200 || card().Enabled != enabled {
			t.Fatal("switch", enabled, w.Code, w.Body.String())
		}
	}
	if w := call(t, h, "PUT", "/api/v1/metadata/providers/tmdb/runtime", token, map[string]bool{"enabled": false}); w.Code != 404 {
		t.Fatal("module switch offered after migration", w.Code)
	}

	// Restoration from the package panel.
	w := call(t, h, "GET", "/api/v1/provider-packages/tmdb", token, nil)
	var state providerPackageState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || state.PreviousVersion != "0.8.0" || state.Package.Manifest.Descriptor.Version != "0.9.0" {
		t.Fatal("package panel", w.Code, w.Body.String())
	}
	if w = call(t, h, "POST", "/api/v1/provider-packages/tmdb/rollback", token, map[string]string{"checksum": state.Package.Checksum, "previousChecksum": state.PreviousChecksum}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	item = card()
	if !item.RuntimeControl || !item.Enabled || item.Available || item.Runtime["serviceAccess"] {
		t.Fatalf("card after restoration %+v", item)
	}
	if s = form(); !s.SecretsConfigured["apiToken"] || s.Values["language"] != "de-DE" || len(s.Services) != 1 || s.Services[0].Name != "tmdb.api.v1" {
		t.Fatalf("settings after restoration %+v", s)
	}
	grant()
	if item = card(); !item.Available || !item.Runtime["serviceAccess"] {
		t.Fatalf("card after consent to the restored release %+v", item)
	}
}

func mustRead(t *testing.T, a providerServiceAccess) authorization.State {
	t.Helper()
	s, err := a.read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// blockingTMDB holds the first API request until released or cancelled.
type blockingTMDB struct {
	inner   http.RoundTripper
	entered chan struct{}
	release chan struct{}
}

func (b *blockingTMDB) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "api.themoviedb.org" {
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
