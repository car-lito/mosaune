package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/authorization"
	f "mosaune/extensionkit/packageformat"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"
)

// Per-source network consent (E3 lot 3a): the example provider (real WASM
// module, local fictional source) with its three declared sources.

type sourceAccessView struct {
	Revision int64 `json:"revision"`
	Granted  []struct {
		Name       string   `json:"name"`
		Operations []string `json:"operations"`
	} `json:"granted"`
	Sources []sourceConsentView `json:"sources"`
}

func readSourceAccess(t *testing.T, h http.Handler, token string) sourceAccessView {
	t.Helper()
	w := call(t, h, "GET", "/api/v1/extensions/"+exampleModule+"/authorizations", token, nil)
	if w.Code != 200 {
		t.Fatal("access", w.Code, w.Body.String())
	}
	var v sourceAccessView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// declaredSources lists every source a module declares, for tests that grant
// the whole module through HTTP (the list is mandatory when granting).
func declaredSources(t *testing.T, h http.Handler, access, token string) []string {
	t.Helper()
	var v sourceAccessView
	if w := call(t, h, "GET", access, token, nil); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Sources) == 0 {
		t.Fatal("declared sources", w.Code, w.Body.String())
	}
	out := []string{}
	for _, s := range v.Sources {
		out = append(out, s.ID)
	}
	return out
}

func grantedSources(v sourceAccessView) []string {
	out := []string{}
	for _, s := range v.Sources {
		if s.Granted {
			out = append(out, s.ID)
		}
	}
	return out
}

type sourceFixture struct {
	c      *catalog
	h      http.Handler
	token  string
	key    ed25519.PrivateKey
	first  f.Package
	p      *genericProvider
	source *fictionalSource
}

func newSourceFixture(t *testing.T) sourceFixture {
	t.Helper()
	c, _ := testCatalog(t)
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	first := exampleArchive(t, key, "1.0.0")
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	p := c.provider("exemple").(*genericProvider)
	source := &fictionalSource{token: "jeton-fictif-42"}
	p.client.Transport = source
	if err := p.setProviderEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if w := call(t, h, "PUT", "/api/v1/extensions/"+exampleModule+"/configuration", token, map[string]any{"values": map[string]string{"jeton": source.token}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	return sourceFixture{c, h, token, key, first, p, source}
}

func (x sourceFixture) put(t *testing.T, body map[string]any) int {
	t.Helper()
	return call(t, x.h, "PUT", "/api/v1/extensions/"+exampleModule+"/authorizations", x.token, body).Code
}

var httpGrant = []map[string]any{{"name": f.HTTPService, "operations": []string{"get"}}}

// The administrator consents source by source; a source without consent is
// refused before any request, while the others work (partial consent,
// owner's decision).
func TestSourceConsentPartialAndRefusedBeforeNetwork(t *testing.T) {
	x := newSourceFixture(t)
	ctx := context.Background()
	v := readSourceAccess(t, x.h, x.token)
	if len(v.Sources) != 3 || len(grantedSources(v)) != 0 {
		t.Fatal("fresh install", v)
	}
	for _, s := range v.Sources {
		if s.ID == "images" && !slices.Equal(s.Destinations, []string{"https://images.exemple.invalid"}) {
			t.Fatal("destinations", s)
		}
	}
	if code := x.put(t, map[string]any{"revision": v.Revision, "granted": httpGrant, "sources": []string{"catalogue"}}); code != 204 {
		t.Fatal("partial grant", code)
	}
	if got := grantedSources(readSourceAccess(t, x.h, x.token)); !slices.Equal(got, []string{"catalogue"}) {
		t.Fatal("granted", got)
	}
	if _, err := x.p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"}); err != nil {
		t.Fatal("consented source", err)
	}
	if _, err := x.p.Artwork(ctx, "", "/affiches/f-001.jpg"); !errors.Is(err, errSourceAccessDenied) || x.source.seen("images.exemple.invalid") {
		t.Fatal("source without consent reached", err, x.source.requests)
	}
	if runtime := x.p.providerRuntime(); !runtime["serviceAccess"] || runtime["sourceAccess"] {
		t.Fatal("card", runtime)
	}
	// All sources: the image is served.
	v = readSourceAccess(t, x.h, x.token)
	if code := x.put(t, map[string]any{"revision": v.Revision, "granted": httpGrant, "sources": []string{"catalogue", "images", "vignettes"}}); code != 204 {
		t.Fatal("full grant", code)
	}
	if _, err := x.p.Artwork(ctx, "", "/affiches/f-001.jpg"); err != nil || !x.source.seen("images.exemple.invalid") {
		t.Fatal("consented image source", err)
	}
	if runtime := x.p.providerRuntime(); !runtime["sourceAccess"] {
		t.Fatal("card", runtime)
	}
	// Withdrawing the module switch withdraws every source.
	v = readSourceAccess(t, x.h, x.token)
	if code := x.put(t, map[string]any{"revision": v.Revision, "granted": []any{}, "sources": []string{}}); code != 204 {
		t.Fatal("revoke", code)
	}
	if got := grantedSources(readSourceAccess(t, x.h, x.token)); len(got) != 0 {
		t.Fatal("sources kept without the switch", got)
	}
	// The list of sources is required: an omitted list never grants them all.
	v = readSourceAccess(t, x.h, x.token)
	if code := x.put(t, map[string]any{"revision": v.Revision, "granted": httpGrant}); code != 400 {
		t.Fatal("switch without a list of sources", code)
	}
	if got := grantedSources(readSourceAccess(t, x.h, x.token)); len(got) != 0 {
		t.Fatal("implicit grant", got)
	}
}

// Writes are checked: declared sources only, no duplicate, no source without
// the module switch, current revision, no unknown field. A refused write
// changes nothing.
func TestSourceConsentWritesAreChecked(t *testing.T) {
	x := newSourceFixture(t)
	v := readSourceAccess(t, x.h, x.token)
	for name, body := range map[string]map[string]any{
		"unknown source":    {"revision": v.Revision, "granted": httpGrant, "sources": []string{"ailleurs"}},
		"duplicate":         {"revision": v.Revision, "granted": httpGrant, "sources": []string{"images", "images"}},
		"without switch":    {"revision": v.Revision, "granted": []any{}, "sources": []string{"images"}},
		"unknown field":     {"revision": v.Revision, "granted": httpGrant, "sources": []string{"images"}, "destinations": []string{"https://attaque.invalid"}},
		"missing revision":  {"granted": httpGrant, "sources": []string{"images"}},
		"missing sources":   {"revision": v.Revision, "granted": httpGrant},
		"null source entry": {"revision": v.Revision, "granted": httpGrant, "sources": []any{nil}},
	} {
		if code := x.put(t, body); code != 400 {
			t.Error(name, code)
		}
	}
	if code := x.put(t, map[string]any{"revision": v.Revision + 1, "granted": httpGrant, "sources": []string{"images"}}); code != 409 {
		t.Error("stale revision", code)
	}
	if after := readSourceAccess(t, x.h, x.token); after.Revision != v.Revision || len(grantedSources(after)) != 0 {
		t.Fatal("refused write changed the consent", after)
	}
	// An adapter without per-source consent refuses the field.
	tmdb := call(t, x.h, "GET", "/api/v1/extensions/"+tmdbConfigurationOwner+"/authorizations", x.token, nil)
	if tmdb.Code == 200 {
		var state authorization.State
		_ = json.Unmarshal(tmdb.Body.Bytes(), &state)
		if w := call(t, x.h, "PUT", "/api/v1/extensions/"+tmdbConfigurationOwner+"/authorizations", x.token, map[string]any{"revision": state.Revision, "granted": state.Granted, "sources": []string{}}); w.Code != 400 {
			t.Error("sources on an adapter without them", w.Code)
		}
	}
}

// Withdrawing one source stops every current call of the module (owner's
// decision): no call outlives a consent it may have used.
func TestSourceConsentWithdrawalCancelsCalls(t *testing.T) {
	x := newSourceFixture(t)
	ctx := context.Background()
	v := readSourceAccess(t, x.h, x.token)
	if code := x.put(t, map[string]any{"revision": v.Revision, "granted": httpGrant, "sources": []string{"catalogue", "images"}}); code != 204 {
		t.Fatal(code)
	}
	x.source.mu.Lock()
	x.source.block, x.source.started = make(chan struct{}), make(chan struct{})
	started := x.source.started
	x.source.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, e := x.p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"})
		done <- e
	}()
	<-started
	v = readSourceAccess(t, x.h, x.token)
	if code := x.put(t, map[string]any{"revision": v.Revision, "granted": httpGrant, "sources": []string{"catalogue"}}); code != 204 {
		t.Fatal("withdraw images", code)
	}
	if e := <-done; !errors.Is(e, errSourceAccessDenied) {
		t.Fatal("call not cancelled", e)
	}
	x.source.mu.Lock()
	x.source.block = nil
	x.source.mu.Unlock()
	// Granting again (same or more) does not cancel anything.
	if _, err := x.p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"}); err != nil {
		t.Fatal("search after withdrawal of another source", err)
	}
}

// An update keeps the consent of unchanged sources; a new source waits. The
// revision changes, so a form opened before cannot grant the unseen source.
func TestSourceConsentUpdateAddsSource(t *testing.T) {
	x := newSourceFixture(t)
	ctx := context.Background()
	v := readSourceAccess(t, x.h, x.token)
	if code := x.put(t, map[string]any{"revision": v.Revision, "granted": httpGrant, "sources": []string{"catalogue", "images", "vignettes"}}); code != 204 {
		t.Fatal(code)
	}
	before := readSourceAccess(t, x.h, x.token)
	next := exampleManifest(t, "1.1.0")
	extra := next.Transport.Sources[1]
	extra.ID, extra.BaseURL = "miroir", "https://miroir.exemple.invalid"
	next.Transport.Sources = append(next.Transport.Sources, extra)
	pack := signExample(t, x.key, next)
	// The preview names the source that will wait (case rendered by the web
	// screen, provider-package-previews.json).
	if w := uploadArchive(t, x.h, x.token, "/api/v1/provider-package-installs/preview", pack.Archive, "", ""); w.Code != 200 {
		t.Fatal("preview", w.Code, w.Body.String())
	} else {
		checkPreviewFacts(t, "update-new-source", w.Body.Bytes())
	}
	if w := uploadArchive(t, x.h, x.token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, x.first.Checksum); w.Code != 201 {
		t.Fatal("update", w.Code, w.Body.String())
	}
	after := readSourceAccess(t, x.h, x.token)
	if got := grantedSources(after); !slices.Equal(got, []string{"catalogue", "images", "vignettes"}) || len(after.Sources) != 4 {
		t.Fatal("update", after)
	}
	if after.Revision == before.Revision {
		t.Fatal("revision unchanged by a new source")
	}
	if code := x.put(t, map[string]any{"revision": before.Revision, "granted": httpGrant, "sources": []string{"catalogue", "images", "vignettes", "miroir"}}); code != 409 {
		t.Fatal("stale form granted an unseen source", code)
	}
	if _, err := x.p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"}); err != nil {
		t.Fatal("unchanged source lost its consent", err)
	}
}

// pausedAccess holds the access lookup of one request, to interleave it with
// a package update (#24).
type pausedAccess struct {
	*genericProvider
	once     sync.Once
	captured chan struct{}
	release  chan struct{}
}

func (p *pausedAccess) ServiceAccess() providerServiceAccess {
	a := p.genericProvider.ServiceAccess()
	p.once.Do(func() { close(p.captured); <-p.release })
	return a
}

// movedImages signs release 1.1.0 where the source "images" moves to another
// address.
func movedImages(t *testing.T, x sourceFixture) f.Package {
	t.Helper()
	next := exampleManifest(t, "1.1.0")
	for i := range next.Transport.Sources {
		if next.Transport.Sources[i].ID == "images" {
			next.Transport.Sources[i].BaseURL = "https://nouvelle-image.exemple.invalid"
		}
	}
	return signExample(t, x.key, next)
}

// imagesGranted returns the destination of "images" when it is granted.
func imagesGranted(t *testing.T, x sourceFixture) string {
	t.Helper()
	for _, s := range readSourceAccess(t, x.h, x.token).Sources {
		if s.ID == "images" && s.Granted {
			return s.Destinations[0]
		}
	}
	return ""
}

// #24: the form shows the sources and the revision of one installed package,
// and a save can never grant a destination the form did not show, whatever
// the order of the read and of an update.
func TestSourceConsentFormAcrossUpdate(t *testing.T) {
	access := "/api/v1/extensions/" + exampleModule + "/authorizations"
	shownImages := func(v sourceAccessView) string {
		for _, s := range v.Sources {
			if s.ID == "images" {
				return s.Destinations[0]
			}
		}
		return ""
	}
	t.Run("read first, update waits", func(t *testing.T) {
		x := newSourceFixture(t)
		paused := &pausedAccess{genericProvider: x.p, captured: make(chan struct{}), release: make(chan struct{})}
		for i, p := range x.c.providers {
			if p == x.p {
				x.c.providers[i] = paused
			}
		}
		var released sync.Once
		release := func() { released.Do(func() { close(paused.release) }) }
		defer release()
		read := make(chan sourceAccessView, 1)
		go func() {
			var v sourceAccessView
			w := call(t, x.h, "GET", access, x.token, nil)
			_ = json.Unmarshal(w.Body.Bytes(), &v)
			read <- v
		}()
		select {
		case <-paused.captured:
		case <-time.After(10 * time.Second):
			t.Fatal("read did not start")
		}
		pack := movedImages(t, x)
		installed := make(chan error, 1)
		go func() {
			x.c.extensionMu.Lock()
			defer x.c.extensionMu.Unlock()
			installed <- x.p.installPackage(context.Background(), pack, x.first.Checksum, false)
		}()
		select {
		case err := <-installed:
			t.Fatal("update committed during a read of the form", err)
		case <-time.After(5 * time.Second): // an update takes well under this
		}
		release()
		shown := <-read
		if err := <-installed; err != nil {
			t.Fatal(err)
		}
		if shownImages(shown) != "https://images.exemple.invalid" {
			t.Fatal("read mixed packages", shown)
		}
		if code := x.put(t, map[string]any{"revision": shown.Revision, "granted": httpGrant, "sources": []string{"images"}}); code != 409 {
			t.Fatal("stale form saved after update", code)
		}
		if got := imagesGranted(t, x); got != "" {
			t.Fatal("unseen destination granted", got)
		}
	})
	t.Run("update first, read shows it", func(t *testing.T) {
		x := newSourceFixture(t)
		pack := movedImages(t, x)
		if w := uploadArchive(t, x.h, x.token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, x.first.Checksum); w.Code != 201 {
			t.Fatal("update", w.Code, w.Body.String())
		}
		shown := readSourceAccess(t, x.h, x.token)
		if shownImages(shown) != "https://nouvelle-image.exemple.invalid" {
			t.Fatal("read after update", shown)
		}
		if code := x.put(t, map[string]any{"revision": shown.Revision, "granted": httpGrant, "sources": []string{"images"}}); code != 204 {
			t.Fatal("current form", code)
		}
		if got := imagesGranted(t, x); got != "https://nouvelle-image.exemple.invalid" {
			t.Fatal("granted", got)
		}
	})
	t.Run("access resolved before update refuses", func(t *testing.T) {
		x := newSourceFixture(t)
		stale := x.p.ServiceAccess()
		state, err := stale.read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		pack := movedImages(t, x)
		if w := uploadArchive(t, x.h, x.token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, x.first.Checksum); w.Code != 201 {
			t.Fatal("update", w.Code, w.Body.String())
		}
		now, err := stale.read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{"images"}
		if err = stale.applySources(context.Background(), authorization.Patch{Revision: &now.Revision, Granted: state.Requested}, &ids); !errors.Is(err, errProviderReplaced) {
			t.Fatal("stale access granted", err)
		}
		if got := imagesGranted(t, x); got != "" {
			t.Fatal("unseen destination granted", got)
		}
	})
	t.Run("restoration and removal", func(t *testing.T) {
		x := newSourceFixture(t)
		pack := movedImages(t, x)
		if w := uploadArchive(t, x.h, x.token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, x.first.Checksum); w.Code != 201 {
			t.Fatal("update", w.Code, w.Body.String())
		}
		before := readSourceAccess(t, x.h, x.token)
		if w := call(t, x.h, "POST", "/api/v1/provider-packages/exemple/rollback", x.token, map[string]string{"checksum": pack.Checksum, "previousChecksum": x.first.Checksum}); w.Code >= 300 {
			t.Fatal("restoration", w.Code, w.Body.String())
		}
		if code := x.put(t, map[string]any{"revision": before.Revision, "granted": httpGrant, "sources": []string{"images"}}); code != 409 {
			t.Fatal("form of the update saved after restoration", code)
		}
		restored := readSourceAccess(t, x.h, x.token)
		if shownImages(restored) != "https://images.exemple.invalid" {
			t.Fatal("restored sources", restored)
		}
		if w := call(t, x.h, "DELETE", "/api/v1/provider-packages/exemple", x.token, map[string]string{"checksum": x.first.Checksum}); w.Code != 204 {
			t.Fatal("removal", w.Code, w.Body.String())
		}
		if w := uploadArchive(t, x.h, x.token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
			t.Fatal("reinstall", w.Code, w.Body.String())
		}
		if code := x.put(t, map[string]any{"revision": restored.Revision, "granted": httpGrant, "sources": []string{"images"}}); code != 409 {
			t.Fatal("form opened before removal saved after reinstall", code)
		}
		if got := imagesGranted(t, x); got != "" {
			t.Fatal("unseen destination granted", got)
		}
	})
}

// Schema 55: a module that had network consent receives the consent of every
// source of its installed package; a module without consent receives none.
func TestSourceConsentMigration(t *testing.T) {
	for _, granted := range []bool{true, false} {
		c, dir := testCatalog(t)
		pub, key, _ := ed25519.GenerateKey(rand.Reader)
		c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
		h, token := handlerFor(t, c, "video")
		first := exampleArchive(t, key, "1.0.0")
		if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
		if granted {
			access := c.provider("exemple").(*genericProvider).ServiceAccess()
			state, err := access.read(context.Background())
			if err == nil {
				err = access.apply(context.Background(), authorization.Patch{Revision: &state.Revision, Granted: state.Requested})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.db.Exec(`DROP TABLE provider_source_consents; PRAGMA user_version=54`); err != nil {
			t.Fatal(err)
		}
		if err := c.close(); err != nil {
			t.Fatal(err)
		}
		next, err := openCatalog(dir)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := readSourceConsents(context.Background(), next.db, exampleModule)
		next.close()
		if err != nil {
			t.Fatal(err)
		}
		if granted && len(stored) != 3 || !granted && len(stored) != 0 {
			t.Fatal("migration", granted, stored)
		}
		if granted && !slices.Equal(stored["catalogue"], []string{"base https://catalogue.exemple.invalid"}) {
			t.Fatal("scope", stored)
		}
	}
}
