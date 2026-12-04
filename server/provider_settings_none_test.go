package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/configuration"
	f "mosaune/extensionkit/packageformat"
	"strings"
	"testing"
)

// musicWithoutSettings is the music example declaring explicitly no setting.
func musicWithoutSettings(t *testing.T, release string) f.Manifest {
	t.Helper()
	m := musicExampleManifest(t, release)
	m.MinCore = "0.0.120"
	m.Settings = configuration.Schema{Version: 1, Title: m.Settings.Title}
	m.Transport.LanguageSetting = ""
	return m
}

// E3 lot 2c (#15): a provider package may declare no setting. It installs,
// shows an empty form, refuses every value, and an update without fields
// keeps the values of a version that declares them (dormant), which come back
// with a rollback.
func TestProviderPackageWithoutSettings(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video,music")
	route := "/api/v1/extensions/" + musicExampleModule + "/configuration"
	read := func() (configuration.State, string) {
		t.Helper()
		w := call(t, h, "GET", route, token, nil)
		var state configuration.State
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil {
			t.Fatal("configuration", w.Code, w.Body.String())
		}
		return state, w.Body.String()
	}
	install := func(pack f.Package, previous string) {
		t.Helper()
		if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, previous); w.Code != 201 {
			t.Fatal("install", w.Code, w.Body.String())
		}
	}

	// A version with the field, and a chosen value.
	first := signMusicExample(t, key, musicExampleManifest(t, "1.0.0"))
	install(first, "")
	state, _ := read()
	if w := call(t, h, "PUT", route, token, map[string]any{"revision": state.Revision, "values": map[string]string{"langue": "en-US"}}); w.Code != 204 {
		t.Fatal("save", w.Code, w.Body.String())
	}

	// Update without fields: an empty form, written as a list; no value is
	// accepted; the stored value stays, dormant.
	none := signMusicExample(t, key, musicWithoutSettings(t, "1.1.0"))
	install(none, first.Checksum)
	state, body := read()
	if len(state.Schema.Fields) != 0 || len(state.Values) != 0 || !strings.Contains(body, `"fields":[]`) {
		t.Fatal("empty schema", body)
	}
	if w := call(t, h, "PUT", route, token, map[string]any{"revision": state.Revision, "values": map[string]string{"langue": "fr-FR"}}); w.Code < 400 {
		t.Fatal("undeclared value accepted", w.Code)
	}
	// It runs: the language is the profile's own.
	p := c.provider("musique-exemple").(*genericProvider)
	source := &musicSource{}
	p.client.Transport = source
	if err := p.setProviderEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	access := p.ServiceAccess()
	granted, err := access.read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = access.apply(ctx, authorization.Patch{Revision: &granted.Revision, Granted: granted.Requested}); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Search(ctx, "", MetadataQuery{Kind: "music", Title: "Lumière"}); err != nil || !source.seen("langue=fr-FR") {
		t.Fatal("search without settings", err, source.requests)
	}

	// Back to the version with the field: the dormant value returns.
	if w := call(t, h, "POST", "/api/v1/provider-packages/musique-exemple/rollback", token, map[string]string{"checksum": none.Checksum, "previousChecksum": first.Checksum}); w.Code != 204 {
		t.Fatal("rollback", w.Code, w.Body.String())
	}
	if state, body = read(); len(state.Schema.Fields) != 1 || string(state.Values["langue"]) != `"en-US"` {
		t.Fatal("dormant value lost", body)
	}

	// A fresh installation without settings, and the minimum core.
	c2, _ := testCatalog(t)
	c2.packageTrust = c.packageTrust
	h2, token2 := handlerFor(t, c2, "video,music")
	if w := uploadArchive(t, h2, token2, "/api/v1/provider-package-installs/install", none.Archive, none.Checksum, ""); w.Code != 201 {
		t.Fatal("fresh install", w.Code, w.Body.String())
	}
	old := musicWithoutSettings(t, "1.0.0")
	old.MinCore = "0.0.119"
	if f.ValidateGeneric(old, version) == nil {
		t.Fatal("package without settings accepted below its minimum core")
	}
	// A transport binding to a setting that does not exist stays invalid.
	bound := musicWithoutSettings(t, "1.0.0")
	bound.Transport.LanguageSetting = "langue"
	if bound.Transport.Validate(bound.Settings) == nil {
		t.Fatal("binding to a missing setting accepted")
	}
}
