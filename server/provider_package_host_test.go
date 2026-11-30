package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/configuration"
	f "mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/registry"
	"os"
	"testing"
)

// Test-only adapter for the E3 demonstration provider. Lot 1 proves the
// generic installer: everything below delegates to providerPackageHost, and
// only the identity and the manifest profile are the adapter's. Lot 2
// replaces this adapter by the generic host adapter (no provider code).
type hostedFixture struct {
	host providerPackageHost
}

const exampleModule = "org.exemple.provider"

func exampleProfile(m f.Manifest, _ string) error {
	d := m.Descriptor
	if m.Adapter != "exemple.v1" || d.ID != exampleModule || len(d.Capabilities) != 1 || d.Capabilities[0] != f.HealthCapability || len(d.Services) != 0 || len(d.Dependencies) != 0 {
		return errors.New("Profil de paquet d’exemple invalide.")
	}
	return nil
}

func (p *hostedFixture) Info() ProviderInfo {
	return ProviderInfo{ID: "exemple", Name: "Source d’exemple", ContractVersion: 1, Kinds: []string{"films"}}
}
func (p *hostedFixture) Search(context.Context, string, MetadataQuery) ([]MetadataCandidate, error) {
	return nil, errors.New("not in lot 1")
}
func (p *hostedFixture) Details(context.Context, string, MetadataSelection) (Metadata, error) {
	return Metadata{}, errors.New("not in lot 1")
}
func (p *hostedFixture) Artwork(context.Context, string, string) ([]byte, error) { return nil, nil }
func (p *hostedFixture) parseProviderPackage(raw []byte) (f.Package, error) {
	pack, _, err := p.host.parse(raw)
	return pack, err
}
func (p *hostedFixture) packageSigner() string { return p.host.keys()[0].Label }
func (p *hostedFixture) packageState(ctx context.Context) (providerPackageState, error) {
	return p.host.state(ctx, map[string]bool{})
}
func (p *hostedFixture) installedPackage(ctx context.Context) (f.Package, error) {
	return p.host.installed(ctx)
}
func (p *hostedFixture) installPackage(ctx context.Context, pack f.Package, expected string, rollback bool) error {
	engine, _, err := p.host.install(ctx, pack, expected, rollback, func(bool) bool { return false })
	if engine != nil {
		_ = engine.Close()
	}
	return err
}
func (p *hostedFixture) rollbackPackage(ctx context.Context, current, previous string) error {
	pack, err := p.host.previousPackage(ctx, previous)
	if err != nil {
		return err
	}
	return p.installPackage(ctx, pack, current, true)
}
func (p *hostedFixture) removePackage(ctx context.Context, checksum string) error {
	return p.host.uninstall(ctx, checksum, nil)
}

func exampleArchive(t *testing.T, key ed25519.PrivateKey, release string, settings configuration.Schema) f.Package {
	t.Helper()
	code, err := os.ReadFile("../extension-kit/examples/provider/module-" + release + ".wasm")
	if err != nil {
		t.Fatal("build the demonstration provider first (node scripts/project.mjs check)", err)
	}
	m := f.Manifest{Schema: 1, Name: "Source d’exemple", Publisher: "Exemple contributeur", Description: "Source fictive locale.", MinCore: "0.0.70", Adapter: "exemple.v1",
		Descriptor: protocol.Descriptor{ID: exampleModule, Version: release, Capabilities: []string{f.HealthCapability}}, Settings: settings}
	raw, err := f.CreateWith(m, code, key, exampleProfile)
	if err != nil {
		t.Fatal(err)
	}
	pub := key.Public().(ed25519.PublicKey)
	pack, _, err := f.ParseSigned(raw, []ed25519.PublicKey{pub}, version, exampleProfile)
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

// E3 lot 1 (criterion carried over from E1): a second provider is installed
// through the normal package routes, its settings are saved, then it is
// updated and restored without losing its key or touching TMDB's package
// and settings. The real WASM startup check must report the provider's own
// identity and version. Only a trusted key is accepted.
func TestSecondProviderPackageLifecycle(t *testing.T) {
	c, _, admin := accountFixture(t)
	admin.enter("setup", map[string]string{"name": "Admin", "password": accountTestPassword, "code": c.auth.code})
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	fixture := &hostedFixture{host: providerPackageHost{db: c.db, provider: "exemple", validate: exampleProfile, keys: func() []trustedKey { return []trustedKey{{Label: "Clé de test", Key: pub}} }}}
	c.providers = append(c.providers, fixture)
	if err := c.setProviderCredential(ctx, "tmdb", "fixture-tmdb-token-123456789"); err != nil {
		t.Fatal(err)
	}
	tmdbBefore, err := c.provider("tmdb").(*tmdbProvider).installedPackage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tmdbSettings := func() string {
		w := admin.request("GET", "/api/v1/extensions/"+tmdbConfigurationOwner+"/configuration", nil)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	tmdbState := tmdbSettings()

	schema := configuration.Schema{Version: 1, Title: "Source d’exemple", Fields: []configuration.Field{{ID: "jeton", Label: "Jeton", Type: "secret", MinLength: 8, MaxLength: 200, Format: "token"}}}
	first, next := exampleArchive(t, key, "1.0.0", schema), exampleArchive(t, key, "1.1.0", schema)

	// A package signed by an untrusted key is refused before anything else.
	_, otherKey, _ := ed25519.GenerateKey(rand.Reader)
	if w := providerUpload(admin, "exemple/preview", exampleArchive(t, otherKey, "1.0.0", schema).Archive, "", ""); w.Code != 400 {
		t.Fatal("untrusted key accepted", w.Code)
	}
	// Install 1.0.0 through the normal routes.
	if w := providerUpload(admin, "exemple/preview", first.Archive, "", ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := providerUpload(admin, "exemple/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Its settings are its own (registered under its module identity).
	path := "/api/v1/extensions/" + exampleModule + "/configuration"
	const secret = "exemple-secret-kept-42"
	if w := admin.request("PUT", path, map[string]any{"values": map[string]string{"jeton": secret}}); w.Code != 204 {
		t.Fatal("settings not saved", w.Code, w.Body.String())
	}
	stored := func() string {
		t.Helper()
		bound, e := (configuration.SQLStore{DB: c.db}).For(exampleModule)
		if e != nil {
			t.Fatal(e)
		}
		v, e := bound.Secret(ctx, "jeton")
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if stored() != secret {
		t.Fatal("secret not stored")
	}
	// Update to 1.1.0, then restore 1.0.0: the key stays.
	if w := providerUpload(admin, "exemple/install", next.Archive, next.Checksum, first.Checksum); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	var state providerPackageState
	w := admin.request("GET", "/api/v1/provider-packages/exemple", nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || state.Package == nil || state.Package.Manifest.Descriptor.Version != "1.1.0" || state.PreviousVersion != "1.0.0" || stored() != secret {
		t.Fatal("update", w.Body.String())
	}
	if w = admin.request("POST", "/api/v1/provider-packages/exemple/rollback", map[string]string{"checksum": next.Checksum, "previousChecksum": first.Checksum}); w.Code != 204 {
		t.Fatal("rollback", w.Code, w.Body.String())
	}
	if got, e := fixture.installedPackage(ctx); e != nil || got.Checksum != first.Checksum || stored() != secret {
		t.Fatal("rollback state", e)
	}
	s, _ := (registry.SQLStore{DB: c.db}).Load(ctx)
	if entry, ok := registryEntryFor(s, exampleModule); !ok || entry.Descriptor.Version != "1.0.0" {
		t.Fatal("registry after rollback", entry)
	}
	// A candidate whose startup check reports another version is refused, state unchanged.
	wrong := exampleArchive(t, key, "1.0.0", schema)
	wrong.Manifest.Descriptor.Version = "1.2.0"
	mismatched, err := f.CreateWith(wrong.Manifest, wrong.Code, key, exampleProfile)
	if err != nil {
		t.Fatal(err)
	}
	mp, _, _ := f.ParseSigned(mismatched, []ed25519.PublicKey{pub}, version, exampleProfile)
	if w = providerUpload(admin, "exemple/install", mp.Archive, mp.Checksum, first.Checksum); w.Code != 409 {
		t.Fatal("failed startup check accepted", w.Code)
	}
	if got, _ := fixture.installedPackage(ctx); got.Checksum != first.Checksum {
		t.Fatal("failed candidate changed the package")
	}
	// TMDB is untouched: package, settings and key.
	if tmdbAfter, e := c.provider("tmdb").(*tmdbProvider).installedPackage(ctx); e != nil || tmdbAfter.Checksum != tmdbBefore.Checksum || tmdbSettings() != tmdbState || c.credential(ctx, "tmdb") != "fixture-tmdb-token-123456789" {
		t.Fatal("other provider changed", e)
	}
	// Removal keeps the settings and key, unregisters the module, TMDB intact.
	if w = admin.request("DELETE", "/api/v1/provider-packages/exemple", map[string]string{"checksum": first.Checksum}); w.Code != 204 {
		t.Fatal("remove", w.Code, w.Body.String())
	}
	s, _ = (registry.SQLStore{DB: c.db}).Load(ctx)
	if _, ok := registryEntryFor(s, exampleModule); ok || stored() != secret {
		t.Fatal("removal state")
	}
	if tmdbAfter, e := c.provider("tmdb").(*tmdbProvider).installedPackage(ctx); e != nil || tmdbAfter.Checksum != tmdbBefore.Checksum {
		t.Fatal("TMDB removed", e)
	}
}

// The expected state is rechecked inside the write transaction: a change
// committed between the first check and the write (another installation, a
// removal, another restoration) refuses the whole operation and leaves the
// other change intact (owner review of 0.0.103).
func TestPackageHostRechecksStateAtWrite(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	h := providerPackageHost{db: c.db, provider: "exemple", validate: exampleProfile, keys: func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }}
	schema := configuration.Schema{Version: 1, Title: "Exemple", Fields: []configuration.Field{{ID: "jeton", Label: "Jeton", Type: "secret", MinLength: 8, MaxLength: 200, Format: "token"}}}
	first, next := exampleArchive(t, key, "1.0.0", schema), exampleArchive(t, key, "1.1.0", schema)
	install := func(pack f.Package, expected string, rollback bool, between func()) error {
		engine, _, err := h.install(ctx, pack, expected, rollback, func(bool) bool {
			if between != nil {
				between()
			}
			return false
		})
		if engine != nil {
			_ = engine.Close()
		}
		return err
	}
	stored := func() (string, string) {
		var current, previous string
		_ = c.db.QueryRow(`SELECT checksum,previous_checksum FROM provider_packages WHERE id='exemple'`).Scan(&current, &previous)
		return current, previous
	}
	// 1. Empty slot: another installation commits 1.0.0 in between.
	err := install(next, "", false, func() {
		if e := install(first, "", false, nil); e != nil {
			t.Fatal(e)
		}
	})
	if current, _ := stored(); !errors.Is(err, errProviderPackageChanged) || current != first.Checksum {
		t.Fatal("stale install over an empty slot", err)
	}
	// 2. Update expected over 1.0.0, removed in between: nothing is recreated.
	err = install(next, first.Checksum, false, func() {
		if e := h.uninstall(ctx, first.Checksum, nil); e != nil {
			t.Fatal(e)
		}
	})
	if current, _ := stored(); !errors.Is(err, errProviderPackageChanged) || current != "" {
		t.Fatal("stale install after removal", err, current)
	}
	// 3. Restoration whose previous version changed in between.
	if err = install(first, "", false, nil); err != nil {
		t.Fatal(err)
	}
	if err = install(next, first.Checksum, false, nil); err != nil {
		t.Fatal(err)
	}
	err = install(first, next.Checksum, true, func() {
		if _, e := c.db.Exec(`UPDATE provider_packages SET previous=NULL,previous_checksum='' WHERE id='exemple'`); e != nil {
			t.Fatal(e)
		}
	})
	if current, previous := stored(); err == nil || current != next.Checksum || previous != "" {
		t.Fatal("stale restoration", err)
	}
	s, _ := (registry.SQLStore{DB: c.db}).Load(ctx)
	if entry, ok := registryEntryFor(s, exampleModule); !ok || entry.Descriptor.Version != "1.1.0" {
		t.Fatal("registry changed by a refused write", entry)
	}
}

// Without an explicit trust, nothing is trusted: the official key is the
// only default, and an empty key list refuses every archive.
func TestPackageTrustIsExplicit(t *testing.T) {
	if keys := officialProviderKeys(); len(keys) != 1 || !keys[0].Key.Equal(trustedProviderKey()) {
		t.Fatal("default trust changed", keys)
	}
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	pack := exampleArchive(t, key, "1.0.0", configuration.Schema{Version: 1, Title: "Exemple", Fields: []configuration.Field{{ID: "jeton", Label: "Jeton", Type: "secret", MinLength: 8, MaxLength: 200, Format: "token"}}})
	if _, _, err := f.ParseSigned(pack.Archive, nil, version, exampleProfile); err == nil {
		t.Fatal("archive accepted without a trusted key")
	}
	h := providerPackageHost{provider: "exemple", validate: exampleProfile, keys: officialProviderKeys}
	if _, _, err := h.parse(pack.Archive); err == nil {
		t.Fatal("community key trusted by default")
	}
}
