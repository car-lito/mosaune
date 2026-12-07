package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/configuration"
	f "mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/registry"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// The E3 demonstration provider: the real WASM module and the manifest from
// extension-kit/examples/provider, signed here with a test key. No server
// code names this provider; tests only reach it through the generic adapter.
const exampleModule = "org.exemple.provider"

func exampleManifest(t *testing.T, release string) f.Manifest {
	t.Helper()
	raw, err := os.ReadFile("../extension-kit/examples/provider/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m f.Manifest
	if err = protocol.DecodeOne(raw, &m); err != nil {
		t.Fatal(err)
	}
	m.Descriptor.Version = release
	return m
}

func signExample(t *testing.T, key ed25519.PrivateKey, m f.Manifest) f.Package {
	t.Helper()
	var code []byte
	var err error
	if m.Provider != nil && m.Provider.ID == "autre" {
		// A module announcing this other identity, so that the startup check
		// passes and the test reaches the write transaction.
		code, err = os.ReadFile("../extension-kit/examples/provider/module-" + m.Provider.ID + ".wasm")
	} else if code, err = os.ReadFile("../extension-kit/examples/provider/module-" + m.Descriptor.Version + ".wasm"); err != nil {
		code, err = os.ReadFile("../extension-kit/examples/provider/module-1.0.0.wasm")
	}
	if err != nil {
		t.Fatal("build the demonstration provider first (node scripts/project.mjs check)", err)
	}
	raw, err := f.CreateWith(m, code, key, f.ValidateGeneric)
	if err != nil {
		t.Fatal(err)
	}
	pack, _, err := f.ParseSigned(raw, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}, version, f.ValidateGeneric)
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func exampleArchive(t *testing.T, key ed25519.PrivateKey, release string) f.Package {
	return signExample(t, key, exampleManifest(t, release))
}

// fictionalSource answers for the two origins declared by the example
// manifest. It is the "local fictional source": nothing leaves the test.
type fictionalSource struct {
	mu       sync.Mutex
	token    string
	requests []string
	block    chan struct{} // when set, /recherche waits until it is closed
	started  chan struct{}
}

func (s *fictionalSource) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL.String())
	block, started := s.block, s.started
	s.mu.Unlock()
	reply := func(status int, body []byte, kind string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	}
	fiche := func(ref, title string) string {
		return `{"ref":"` + ref + `","titre":"` + title + `","annee":2011,"resume":"Fictif.","affiche":"/affiches/` + ref + `.jpg","sortie":"2011-01-01"}`
	}
	switch {
	case r.URL.Host == "images.exemple.invalid" && r.URL.Path == "/affiches/f-001.jpg",
		r.URL.Host == "vignettes.exemple.invalid" && r.URL.Path == "/k-abc123/vignette.jpg":
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 6)), nil)
		return reply(200, b.Bytes(), "image/jpeg")
	case r.URL.Host != "catalogue.exemple.invalid":
		return nil, errors.New("undeclared host reached")
	case r.Header.Get("Authorization") != "Bearer "+s.token:
		return reply(401, []byte(`{}`), "application/json")
	case r.URL.Path == "/recherche":
		if block != nil {
			close(started)
			select {
			case <-block:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return reply(200, []byte(`{"resultats":[{"ref":"f-001","titre":"Lumière d’hiver","titreOriginal":"Winter Light","annee":2011,"resume":"Une fiche fictive."},{"ref":"../x","titre":"Ignorée","annee":2000}]}`), "application/json")
	case r.URL.Path == "/oeuvres/f-001":
		title := "Lumière d’hiver"
		if r.URL.Query().Get("langue") == "en-US" {
			title = "Winter Light"
		}
		return reply(200, []byte(`{"titre":"`+title+`","annee":2011,"resume":"Une fiche fictive.","affiche":"/affiches/f-001.jpg","genres":["Drame"],"duree":95,"participants":[{"ref":"p-1","nom":"Camille Exemple","role":"Réalisation","portrait":"/portraits/p-1.jpg"}],"videos":[{"nom":"Bande-annonce","cle":"k-abc123","langue":"fr"}]}`), "application/json")
	// Catalogue operations declared by the example manifest (E3 lot 2b).
	case r.URL.Path == "/decouverte":
		return reply(200, []byte(`{"pages":3,"oeuvres":[`+fiche("f-001", "Lumière d’hiver")+`,`+fiche("f-002", "Neige fictive")+`]}`), "application/json")
	case r.URL.Path == "/oeuvres/f-001/similaires":
		return reply(200, []byte(`{"pages":1,"oeuvres":[`+fiche("f-002", "Neige fictive")+`]}`), "application/json")
	case r.URL.Path == "/selections/a-l-affiche":
		return reply(200, []byte(`{"oeuvres":[`+fiche("f-003", "Printemps fictif")+`]}`), "application/json")
	case r.URL.Path == "/personnes/p-1":
		return reply(200, []byte(`{"nom":"Camille Exemple","biographie":"Personne fictive.","naissance":"2000","portrait":"/portraits/p-1.jpg","oeuvres":[`+fiche("f-001", "Lumière d’hiver")+`]}`), "application/json")
	case r.URL.Path == "/oeuvres/f-001/affiches":
		return reply(200, []byte(`{"affiches":[{"chemin":"/affiches/f-001-b.jpg","langue":"fr","largeur":400,"hauteur":600}]}`), "application/json")
	case r.URL.Path == "/oeuvres/f-001/identifiants":
		return reply(200, []byte(`{"imdb":"tt0000001"}`), "application/json")
	}
	return reply(404, []byte(`{}`), "application/json")
}

func (s *fictionalSource) seen(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.requests {
		if strings.Contains(r, part) {
			return true
		}
	}
	return false
}

func uploadArchive(t *testing.T, h http.Handler, token, path string, raw []byte, checksum, previous string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "http://127.0.0.1"+path, bytes.NewReader(raw))
	r.Header.Set("X-Mosaune-Token", token)
	r.Header.Set("X-Mosaune-Package-Checksum", checksum)
	r.Header.Set("X-Mosaune-Previous-Checksum", previous)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// E3 lot 2: a provider unknown to the server is installed from its signed
// WASM package through the normal routes, configured, granted network access,
// then searched and identified through the generic adapter, against a local
// fictional source. Update, restoration, deactivation during a call, removal
// and a restart are covered; TMDB is untouched.
func TestGenericProviderFromPackage(t *testing.T) {
	c, dir := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "Clé de test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	tmdbBefore, err := c.provider("tmdb").(*tmdbProvider).installedPackage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, next := exampleArchive(t, key, "1.0.0"), exampleArchive(t, key, "1.1.0")
	const installs = "/api/v1/provider-package-installs/"

	// Untrusted key, reserved identity: refused before anything is written.
	_, otherKey, _ := ed25519.GenerateKey(rand.Reader)
	if w := uploadArchive(t, h, token, installs+"preview", exampleArchive(t, otherKey, "1.0.0").Archive, "", ""); w.Code != 400 {
		t.Fatal("untrusted key accepted", w.Code)
	}
	reserved := exampleManifest(t, "1.0.0")
	reserved.Provider.ID = "tmdb"
	if w := uploadArchive(t, h, token, installs+"preview", signExample(t, key, reserved).Archive, "", ""); w.Code != 409 {
		t.Fatal("reserved identity accepted", w.Code, w.Body.String())
	}
	// Preview names the provider and shows the requested network access.
	w := uploadArchive(t, h, token, installs+"preview", first.Archive, "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"provider":"exemple"`) || !strings.Contains(w.Body.String(), "catalogue.exemple.invalid") {
		t.Fatal("preview", w.Code, w.Body.String())
	}
	if c.provider("exemple") != nil {
		t.Fatal("preview composed the provider")
	}
	if w = uploadArchive(t, h, token, installs+"install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal("install", w.Code, w.Body.String())
	}
	p, ok := c.provider("exemple").(*genericProvider)
	if !ok {
		t.Fatal("provider not composed")
	}
	source := &fictionalSource{token: "jeton-fictif-42"}
	p.client.Transport = source
	if info := p.Info(); info.Name != "Source d’exemple" || len(info.Kinds) != 1 || info.Kinds[0] != "films" || !info.RequiresCredential {
		t.Fatal("declared identity", info)
	}

	// A film to identify.
	media := t.TempDir()
	putFile(t, media, "Lumiere.d.hiver.2011.mp4", "data")
	if _, err = c.scan(testContext(ctx), library{Path: media, Kind: "films"}, true); err != nil {
		t.Fatal(err)
	}
	item := getItems(t, c)[0]
	search := func() *httptest.ResponseRecorder {
		return call(t, h, "POST", "/api/v1/media/"+item.ID+"/search-metadata", token, map[string]string{"provider": "exemple", "query": "Lumière"})
	}
	// Installed paused, then access refused until the administrator grants it.
	if w = search(); w.Code != 502 || source.seen("/recherche") {
		t.Fatal("paused provider searched", w.Code, w.Body.String())
	}
	if w = call(t, h, "PUT", "/api/v1/metadata/providers/exemple/state", token, map[string]bool{"enabled": true}); w.Code != 200 {
		t.Fatal("enable", w.Code, w.Body.String())
	}
	if w = search(); w.Code != 502 || !strings.Contains(w.Body.String(), "accès en ligne") || source.seen("/recherche") {
		t.Fatal("network used without consent", w.Code, w.Body.String())
	}
	access := "/api/v1/extensions/" + exampleModule + "/authorizations"
	var state authorization.State
	if w = call(t, h, "GET", access, token, nil); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || len(state.Requested) != 1 || len(state.Granted) != 0 {
		t.Fatal("access state", w.Code, w.Body.String())
	}
	if w = call(t, h, "PUT", access, token, map[string]any{"revision": state.Revision, "granted": state.Requested, "sources": declaredSources(t, h, access, token)}); w.Code != 204 {
		t.Fatal("grant", w.Code, w.Body.String())
	}
	// No key yet: the host refuses before contacting the source.
	if w = search(); w.Code != 502 || !strings.Contains(w.Body.String(), "Configurez") || source.seen("/recherche") {
		t.Fatal("missing key", w.Code, w.Body.String())
	}
	settings := "/api/v1/extensions/" + exampleModule + "/configuration"
	if w = call(t, h, "PUT", settings, token, map[string]any{"values": map[string]string{"jeton": source.token}}); w.Code != 204 {
		t.Fatal("settings", w.Code, w.Body.String())
	}
	var candidates []MetadataCandidate
	if w = search(); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &candidates) != nil || len(candidates) != 1 || candidates[0].ID != "f-001" || candidates[0].OriginalTitle != "Winter Light" {
		t.Fatal("search", w.Code, w.Body.String())
	}
	if !source.seen("langue=fr-FR") || strings.Contains(strings.Join(source.requests, " "), source.token) {
		t.Fatal("language or credential in URL", source.requests)
	}
	// Identification: details, contributors and artwork through the host.
	if w = call(t, h, "PUT", "/api/v1/media/"+item.ID+"/identify", token, map[string]string{"provider": "exemple", "id": "f-001"}); w.Code != 204 {
		t.Fatal("identify", w.Code, w.Body.String())
	}
	md := getItems(t, c)[0].Metadata
	if md.Title != "Lumière d’hiver" || md.Provider != "exemple" || md.ProviderID != "f-001" || md.Runtime != 95 || md.ImageID == "" || len(md.Contributors) != 1 || md.Contributors[0].Image != assetURL("exemple", "/portraits/p-1.jpg") || md.Origins["title"] != "exemple" {
		t.Fatal("details", md)
	}
	// The language setting declared by the package reaches the source.
	if w = call(t, h, "PUT", settings, token, map[string]any{"values": map[string]string{"langue": "en-US"}}); w.Code != 204 {
		t.Fatal("language", w.Code, w.Body.String())
	}
	if got, e := p.Details(ctx, "", MetadataSelection{Kind: "films", ID: "f-001"}); e != nil || got.Title != "Winter Light" {
		t.Fatal("language setting", got.Title, e)
	}
	// Update keeps activation, consent and key; restoration too.
	if w = uploadArchive(t, h, token, installs+"preview", next.Archive, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"previousVersion":"1.0.0"`) {
		t.Fatal("update preview", w.Code, w.Body.String())
	}
	if w = uploadArchive(t, h, token, installs+"install", next.Archive, next.Checksum, first.Checksum); w.Code != 201 {
		t.Fatal("update", w.Code, w.Body.String())
	}
	if w = search(); w.Code != 200 {
		t.Fatal("search after update", w.Code, w.Body.String())
	}
	if w = call(t, h, "POST", "/api/v1/provider-packages/exemple/rollback", token, map[string]string{"checksum": next.Checksum, "previousChecksum": first.Checksum}); w.Code != 204 {
		t.Fatal("rollback", w.Code, w.Body.String())
	}
	if got, _ := p.installedPackage(ctx); got.Checksum != first.Checksum || !providerAvailable(p) {
		t.Fatal("rollback state")
	}
	// Deactivation during a call cancels it; no result is kept.
	source.mu.Lock()
	source.block, source.started = make(chan struct{}), make(chan struct{})
	started := source.started
	source.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, e := p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière nouvelle"})
		done <- e
	}()
	<-started
	if w = call(t, h, "PUT", "/api/v1/metadata/providers/exemple/state", token, map[string]bool{"enabled": false}); w.Code != 200 {
		t.Fatal("disable", w.Code, w.Body.String())
	}
	if e := <-done; !errors.Is(e, errProviderDisabled) {
		t.Fatal("call not cancelled", e)
	}
	source.mu.Lock()
	source.block = nil
	source.mu.Unlock()
	// TMDB is untouched.
	if after, e := c.provider("tmdb").(*tmdbProvider).installedPackage(ctx); e != nil || after.Checksum != tmdbBefore.Checksum {
		t.Fatal("TMDB changed", e)
	}
	// A restart composes the installed provider again, paused as chosen.
	if err = c.close(); err != nil {
		t.Fatal(err)
	}
	testPackageTrust = c.packageTrust
	reopened, err := openCatalog(dir)
	testPackageTrust = nil
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.close() })
	again, ok := reopened.provider("exemple").(*genericProvider)
	if !ok || providerEnabled(again) || again.Info().Name != "Source d’exemple" {
		t.Fatal("restart composition")
	}
	// Removal keeps settings and stored metadata, and unregisters the module.
	if err = again.removePackage(ctx, first.Checksum); err != nil {
		t.Fatal(err)
	}
	if _, err = again.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"}); err == nil || providerAvailable(again) {
		t.Fatal("removed provider searched", err)
	}
	if err = again.setProviderEnabled(ctx, true); err == nil {
		t.Fatal("removed provider enabled")
	}
	s, _ := (registry.SQLStore{DB: reopened.db}).Load(ctx)
	if _, ok := registryEntryFor(s, exampleModule); ok {
		t.Fatal("module still registered")
	}
	if secret, _ := again.ReadCredential(ctx); secret != "" {
		t.Fatal("credential read without package")
	}
	bound, err := (configuration.SQLStore{DB: reopened.db}).For(exampleModule)
	if err != nil {
		t.Fatal(err)
	}
	if secret, e := bound.Secret(ctx, "jeton"); e != nil || secret != source.token {
		t.Fatal("key removed with the package", e)
	}
}

// The host side of metadata.http.v1 refuses everything the manifest does not
// declare: unknown or image sources, the credential's query key, oversized
// queries and another operation. Nothing reaches the network.
func TestGenericProviderServiceBounds(t *testing.T) {
	c, _ := testCatalog(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	pack := exampleArchive(t, key, "1.0.0")
	p := newGenericProvider(c, "exemple")
	source := &fictionalSource{token: "jeton-fictif-42"}
	p.client.Transport = source
	profile := *pack.Manifest.Transport
	long := map[string]string{}
	for i := 0; i < 17; i++ {
		long[string(rune('a'+i))] = "x"
	}
	for _, request := range []any{
		map[string]any{"source": "ailleurs", "path": "/recherche"},
		map[string]any{"source": "images", "path": "/affiches/f-001.jpg"},
		map[string]any{"source": "catalogue", "path": "//autre.invalid/x"},
		map[string]any{"source": "catalogue", "path": "/../secret"},
		map[string]any{"source": "catalogue", "path": "/recherche", "query": long},
		map[string]any{"source": "catalogue", "path": "/recherche", "query": map[string]string{"bad key": "x"}},
		map[string]any{"source": "catalogue", "path": "/recherche", "method": "POST"},
	} {
		raw, _ := json.Marshal(request)
		if _, err := p.fetch(context.Background(), pack, profile, "get", raw); err == nil {
			t.Fatal("request accepted", request)
		}
	}
	raw, _ := json.Marshal(map[string]any{"source": "catalogue", "path": "/recherche"})
	if _, err := p.fetch(context.Background(), pack, profile, "post", raw); err == nil {
		t.Fatal("operation accepted")
	}
	if len(source.requests) != 0 {
		t.Fatal("network reached", source.requests)
	}
	// Image references follow the declared grammar only.
	p.last = pack.Manifest
	for _, ref := range []string{"https://ailleurs.invalid/a.jpg", "/a/../b.jpg", "//x/a.jpg", "/a.svg", "/a/./b.jpg"} {
		if p.validImage(ref) || p.ImageReferenceKinds(ref) != nil {
			t.Fatal("image reference accepted", ref)
		}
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
	h := providerPackageHost{db: c.db, provider: "exemple", validate: genericProfile("exemple"), keys: func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }}
	first, next := exampleArchive(t, key, "1.0.0"), exampleArchive(t, key, "1.1.0")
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
// only default, an empty key list refuses every archive, and a package for
// one provider cannot be installed as another.
func TestPackageTrustIsExplicit(t *testing.T) {
	if keys := officialProviderKeys(); len(keys) != 1 || !keys[0].Key.Equal(trustedProviderKey()) {
		t.Fatal("default trust changed", keys)
	}
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	pack := exampleArchive(t, key, "1.0.0")
	if _, _, err := f.ParseSigned(pack.Archive, nil, version, f.ValidateGeneric); err == nil {
		t.Fatal("archive accepted without a trusted key")
	}
	h := providerPackageHost{provider: "exemple", validate: genericProfile("exemple"), keys: officialProviderKeys}
	if _, _, err := h.parse(pack.Archive); err == nil {
		t.Fatal("community key trusted by default")
	}
	other := providerPackageHost{provider: "autre", validate: genericProfile("autre"), keys: func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }}
	if _, _, err := other.parse(pack.Archive); err == nil {
		t.Fatal("package installed under another provider identity")
	}
}

// A module identity belongs to one provider for good (owner review of
// 0.0.105): neither another package nor a validator that lets the name
// through can take the registry entry, settings, keys or consents of
// another module. The check runs in the write transaction.
func TestModuleIdentityIsOwned(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	registered := func(id string) registry.Entry {
		s, _ := (registry.SQLStore{DB: c.db}).Load(ctx)
		e, _ := registryEntryFor(s, id)
		return e
	}
	tmdbBefore := registered(tmdbConfigurationOwner)
	// The official namespace is refused by the generic profile.
	official := exampleManifest(t, "1.0.0")
	official.Descriptor.ID = tmdbConfigurationOwner
	if err := f.ValidateGeneric(official, version); err == nil {
		t.Fatal("official module name accepted")
	}
	// Even through a profile that lets it pass, the transaction refuses it.
	code, _ := os.ReadFile("../extension-kit/examples/provider/module-1.0.0.wasm")
	loose := func(m f.Manifest, core string) error { return nil }
	raw, err := f.CreateWith(official, code, key, loose)
	if err != nil {
		t.Fatal(err)
	}
	stolen, _, err := f.ParseSigned(raw, []ed25519.PublicKey{pub}, version, loose)
	if err != nil {
		t.Fatal(err)
	}
	thief := providerPackageHost{db: c.db, provider: "exemple", validate: loose, keys: c.providerTrust}
	tx, _ := c.db.BeginTx(ctx, nil)
	err = thief.commit(ctx, tx, stolen, f.Package{}, false, false)
	tx.Rollback()
	if !errors.Is(err, errModuleTaken) || registered(tmdbConfigurationOwner).CodeSHA256 != tmdbBefore.CodeSHA256 {
		t.Fatal("TMDB module taken", err)
	}
	// Two providers cannot share a module: the second is refused, the first
	// keeps its package, even after its removal (settings and keys remain).
	first := exampleArchive(t, key, "1.0.0")
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Its program announces "autre": the startup check passes, so only the
	// ownership check can refuse it. A fresh module name for "autre" installs.
	other := exampleManifest(t, "1.0.0")
	other.Provider.ID = "autre"
	copied := signExample(t, key, other)
	taken := func(w *httptest.ResponseRecorder) bool {
		var body struct{ Error string }
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code == 409 && body.Error == errModuleTaken.Error()
	}
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", copied.Archive, copied.Checksum, ""); !taken(w) || c.provider("autre") != nil {
		t.Fatal("module shared by two providers", w.Code, w.Body.String())
	}
	if err = c.provider("exemple").(*genericProvider).removePackage(ctx, first.Checksum); err != nil {
		t.Fatal(err)
	}
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", copied.Archive, copied.Checksum, ""); !taken(w) {
		t.Fatal("removed provider's module taken", w.Code, w.Body.String())
	}
	distinct := exampleManifest(t, "1.0.0")
	distinct.Provider.ID = "autre"
	distinct.Descriptor.ID = "org.exemple.autre"
	if own := signExample(t, key, distinct); !func() bool {
		w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", own.Archive, own.Checksum, "")
		return w.Code == 201 && c.provider("autre") != nil
	}() {
		t.Fatal("the same program under its own module name must install")
	}
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal("owner cannot reinstall", w.Code, w.Body.String())
	}
}

// An update or restoration that adds or changes a network origin withdraws
// the consent of that source (owner review of 0.0.105, per source since E3
// lot 3): nothing is sent to the new origin until the administrator grants
// it again, while the module switch and unchanged sources keep theirs.
func TestChangedSourceWithdrawsConsent(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	first := exampleArchive(t, key, "1.0.0")
	same := exampleArchive(t, key, "1.1.0")
	moved := exampleManifest(t, "1.1.0")
	for i := range moved.Transport.Sources {
		if moved.Transport.Sources[i].Format == "json" {
			moved.Transport.Sources[i].BaseURL = "https://other.exemple.invalid"
		}
	}
	next := signExample(t, key, moved)
	install := func(pack f.Package, previous string) {
		t.Helper()
		if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, previous); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	install(first, "")
	p := c.provider("exemple").(*genericProvider)
	source := &fictionalSource{token: "jeton-fictif-42"}
	p.client.Transport = source
	if err := p.setProviderEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	grant := func() {
		t.Helper()
		access := p.ServiceAccess()
		state, err := access.read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = access.apply(ctx, authorization.Patch{Revision: &state.Revision, Granted: state.Requested}); err != nil {
			t.Fatal(err)
		}
	}
	grant()
	if w := call(t, h, "PUT", "/api/v1/extensions/"+exampleModule+"/configuration", token, map[string]any{"values": map[string]string{"jeton": source.token}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	search := func() error {
		_, err := p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"})
		return err
	}
	// Same origins, update then restoration: the consent is kept.
	install(same, first.Checksum)
	if err := search(); err != nil {
		t.Fatal("consent lost without a new origin", err)
	}
	if w := call(t, h, "POST", "/api/v1/provider-packages/exemple/rollback", token, map[string]string{"checksum": same.Checksum, "previousChecksum": first.Checksum}); w.Code != 204 {
		t.Fatal("rollback", w.Code, w.Body.String())
	}
	if err := search(); err != nil {
		t.Fatal("consent lost by a restoration without a new origin", err)
	}
	// A new origin: refused before any request, until granted again.
	install(next, first.Checksum)
	if err := search(); !errors.Is(err, errSourceAccessDenied) || source.seen("other.exemple.invalid") {
		t.Fatal("new origin used under old consent", err, source.requests)
	}
	// Only the changed source waits: the module switch and the unchanged
	// image sources keep their consent.
	if view, err := p.ServiceAccess().view(ctx); err != nil || !view.Allows(f.HTTPService, "get") || len(view.Sources) != 3 {
		t.Fatal("module switch", view, err)
	} else {
		for _, s := range view.Sources {
			if s.Granted != (s.ID != "catalogue") {
				t.Fatal("source consent", s)
			}
		}
	}
	if runtime := p.providerRuntime(); !runtime["serviceAccess"] || runtime["sourceAccess"] {
		t.Fatal("card", runtime)
	}
	grant()
	// The fictional source does not serve this origin: only the attempt counts.
	if err := search(); errors.Is(err, errSourceAccessDenied) || !source.seen("other.exemple.invalid") {
		t.Fatal("new consent", err)
	}
	// Restoring the previous origin is also a change: consent withdrawn again.
	if w := call(t, h, "POST", "/api/v1/provider-packages/exemple/rollback", token, map[string]string{"checksum": next.Checksum, "previousChecksum": first.Checksum}); w.Code != 204 {
		t.Fatal("rollback", w.Code, w.Body.String())
	}
	if err := search(); !errors.Is(err, errSourceAccessDenied) {
		t.Fatal("restored origin used under the newer consent", err)
	}
}

// A consent kept after a removal never covers a reinstallation (owner review
// of 0.0.106): a package reinstalled with another source, or even the same
// one, starts without network access until the administrator grants it.
func TestReinstallNeedsConsent(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	first := exampleArchive(t, key, "1.0.0")
	moved := exampleManifest(t, "1.1.0")
	for i := range moved.Transport.Sources {
		if moved.Transport.Sources[i].Format == "json" {
			moved.Transport.Sources[i].BaseURL = "https://other.exemple.invalid"
		}
	}
	next := signExample(t, key, moved)
	install := func(pack f.Package) {
		t.Helper()
		if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	install(first)
	p := c.provider("exemple").(*genericProvider)
	source := &fictionalSource{token: "jeton-fictif-42"}
	p.client.Transport = source
	grant := func() {
		t.Helper()
		access := p.ServiceAccess()
		state, err := access.read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = access.apply(ctx, authorization.Patch{Revision: &state.Revision, Granted: state.Requested}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.setProviderEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	grant()
	if w := call(t, h, "PUT", "/api/v1/extensions/"+exampleModule+"/configuration", token, map[string]any{"values": map[string]string{"jeton": source.token}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	search := func() error {
		_, err := p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"})
		return err
	}
	if err := search(); err != nil {
		t.Fatal(err)
	}
	for _, pack := range []f.Package{next, first} {
		installed, _ := p.installedPackage(ctx)
		if err := p.removePackage(ctx, installed.Checksum); err != nil {
			t.Fatal(err)
		}
		install(pack)
		if err := p.setProviderEnabled(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := search(); !errors.Is(err, errProviderAccessDenied) || (pack.Checksum == next.Checksum && source.seen("other.exemple.invalid")) {
			t.Fatal("reinstallation used a consent kept from before its removal", pack.Manifest.Descriptor.Version, err)
		}
		grant()
		if err := search(); errors.Is(err, errProviderAccessDenied) {
			t.Fatal("new consent", err)
		}
	}
	// The key entered before the removal is kept, as documented.
	if got, _ := p.ReadCredential(ctx); got == "" {
		t.Fatal("credential lost by the removal")
	}
}

// Schema 54 binds existing provider modules (current and previous packages)
// to their provider, and TMDB's module even without its package.
func TestProviderModulesMigration(t *testing.T) {
	c, dir := testCatalog(t)
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	first := exampleArchive(t, key, "1.0.0")
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, err := c.db.Exec(`DROP TABLE provider_modules; PRAGMA user_version=53`); err != nil {
		t.Fatal(err)
	}
	if err := c.close(); err != nil {
		t.Fatal(err)
	}
	testPackageTrust = c.packageTrust
	next, err := openCatalog(dir)
	testPackageTrust = nil
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { next.close() })
	owners := map[string]string{}
	rows, err := next.db.Query(`SELECT module,provider FROM provider_modules`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var m, p string
		_ = rows.Scan(&m, &p)
		owners[m] = p
	}
	rows.Close()
	if owners[exampleModule] != "exemple" || owners[tmdbConfigurationOwner] != "tmdb" {
		t.Fatal("bindings", owners)
	}
}
