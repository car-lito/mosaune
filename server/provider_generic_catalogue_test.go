package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/authorization"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	video "mosaune/extensionkit/capabilities/video/v1"
	f "mosaune/extensionkit/packageformat"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// readyExample installs the example package through the normal routes, then
// enables it, grants its network access and stores its token, as an
// administrator would.
func readyExample(t *testing.T) (*catalog, http.Handler, string, *genericProvider, *fictionalSource, ed25519.PrivateKey, f.Package) {
	t.Helper()
	c, _ := testCatalog(t)
	ctx := context.Background()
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
	if err := p.setProviderEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	access := p.ServiceAccess()
	state, err := access.read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = access.apply(ctx, authorization.Patch{Revision: &state.Revision, Granted: state.Requested}); err != nil {
		t.Fatal(err)
	}
	if w := call(t, h, "PUT", "/api/v1/extensions/"+exampleModule+"/configuration", token, map[string]any{"values": map[string]string{"jeton": source.token}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	return c, h, token, p, source, key, first
}

func exampleInfo(t *testing.T, c *catalog) ProviderInfo {
	t.Helper()
	for _, info := range c.providerInfo(context.Background()) {
		if info.ID == "exemple" {
			return info
		}
	}
	t.Fatal("provider missing")
	return ProviderInfo{}
}

// E3 lot 2b: discovery, shelves, people, posters, identifiers and video links
// run from the package's declarations only, through the generic adapter,
// against the local fictional source. Without a declaration, nothing is
// offered and a module's undeclared output is refused.
func TestGenericProviderCatalogue(t *testing.T) {
	c, h, token, p, source, key, first := readyExample(t)
	ctx := context.Background()
	info := exampleInfo(t, c)
	if !info.Discovery || !info.Profiles || info.Catalogue == nil || len(info.Catalogue.Shelves) != 1 {
		t.Fatal("declared functions not announced", info)
	}
	// Discovery: text search with pages, then similar works.
	page, err := p.Discover(ctx, "", DiscoveryQuery{Kind: "films", Query: "Lumière", Page: 1})
	if err != nil || len(page.Items) != 2 || page.Pages != 3 || page.Items[0].Provider != "exemple" || page.Items[0].ProviderID != "f-001" || page.Items[0].ArtworkRef != "/affiches/f-001.jpg" {
		t.Fatal("discover", page, err)
	}
	if !source.seen("texte=Lumi") || !source.seen("langue=fr-FR") {
		t.Fatal("discover request", source.requests)
	}
	similar, err := p.Discover(ctx, "", DiscoveryQuery{Kind: "films", Seed: "f-001", Page: 1})
	if err != nil || len(similar.Items) != 1 || similar.Items[0].ProviderID != "f-002" {
		t.Fatal("similar", similar, err)
	}
	// Declared shelf through the normal route; region from the profile.
	w := call(t, h, "POST", "/api/v1/shelves", token, map[string]string{"provider": "exemple", "kind": "films", "shelf": "a-l-affiche"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Printemps fictif") || !source.seen("region=FR") {
		t.Fatal("shelf", w.Code, w.Body.String())
	}
	if _, err = p.Shelf(ctx, "", "inconnue", "films"); !errors.Is(err, errGenericUndeclared) {
		t.Fatal("undeclared shelf", err)
	}
	// People page through the normal route.
	w = call(t, h, "GET", "/api/v1/people/exemple/p-1", token, nil)
	var person PersonProfile
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &person) != nil || person.Name != "Camille Exemple" || person.Image != assetURL("exemple", "/portraits/p-1.jpg") || len(person.Works) != 1 {
		t.Fatal("profile", w.Code, w.Body.String())
	}
	// Posters, with host-made addresses.
	options, err := c.posterOptions(ctx, posterTarget{provider: "exemple", kind: "films", id: "f-001"})
	if err != nil || len(options) != 1 || options[0].Ref != "/affiches/f-001-b.jpg" || options[0].Image != assetURL("exemple", "/affiches/f-001-b.jpg") {
		t.Fatal("posters", options, err)
	}
	// Identifier routes: declared namespace, own namespace, undeclared one.
	if id, err := p.ResolveIdentifier(ctx, "", metadata.IdentifierQuery{Kind: "films", ID: "f-001", Namespace: "imdb"}); err != nil || id != "tt0000001" {
		t.Fatal("identifier", id, err)
	}
	if id, err := p.ResolveIdentifier(ctx, "", metadata.IdentifierQuery{Kind: "films", ID: "f-001", Namespace: "exemple"}); err != nil || id != "f-001" {
		t.Fatal("own identifier", id, err)
	}
	if _, err := p.ResolveIdentifier(ctx, "", metadata.IdentifierQuery{Kind: "films", ID: "f-001", Namespace: "tvdb"}); err == nil {
		t.Fatal("undeclared identifier resolved")
	}
	// Video links in the declared form; thumbnail fetched by the host on the
	// declared thumbnail source.
	md, err := p.Details(ctx, "", MetadataSelection{Kind: "films", ID: "f-001"})
	if err != nil || len(md.Trailers) != 1 || md.Trailers[0].URL != "https://videos.exemple.invalid/voir?v=k-abc123" || md.Trailers[0].Thumbnail != assetURL("exemple", "ve:k-abc123") {
		t.Fatal("trailers", md.Trailers, err)
	}
	if kinds := p.ImageReferenceKinds("ve:k-abc123"); len(kinds) != 1 {
		t.Fatal("thumbnail reference", kinds)
	}
	if data, err := p.Artwork(ctx, "", "ve:k-abc123"); err != nil || len(data) == 0 || !source.seen("vignettes.exemple.invalid/k-abc123/vignette.jpg") {
		t.Fatal("thumbnail", err)
	}
	for _, bad := range []string{"ve:", "ve:../x", "yt:k-abc123", "ve:k abc"} {
		if _, err := p.Artwork(ctx, "", bad); err == nil {
			t.Fatal("thumbnail accepted", bad)
		}
	}

	// Update to a package with the same sources but without declarations (the
	// 0.0.105 form): nothing is offered any more, and the module's video
	// links, now undeclared, make the details refused.
	plain := exampleManifest(t, "1.1.0")
	plain.MinCore, plain.Discovery, plain.Identifiers = "0.0.105", nil, nil
	plain.Provider.Catalogue, plain.Provider.Videos = nil, nil
	plain.Descriptor.Capabilities = plain.Descriptor.Capabilities[:3]
	next := signExample(t, key, plain)
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", next.Archive, next.Checksum, first.Checksum); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	info = exampleInfo(t, c)
	if info.Discovery || info.Profiles || info.Catalogue == nil || len(info.Catalogue.Shelves) != 0 {
		t.Fatal("undeclared functions announced", info)
	}
	if _, err = p.Discover(ctx, "", DiscoveryQuery{Kind: "films", Query: "Lumière", Page: 1}); !errors.Is(err, errGenericUndeclared) {
		t.Fatal("undeclared discovery", err)
	}
	if w = call(t, h, "GET", "/api/v1/people/exemple/p-1", token, nil); w.Code != 404 {
		t.Fatal("undeclared people", w.Code)
	}
	if options, err = c.posterOptions(ctx, posterTarget{provider: "exemple", kind: "films", id: "f-001"}); err != nil || len(options) != 0 {
		t.Fatal("undeclared posters", options, err)
	}
	if _, err = p.ResolveIdentifier(ctx, "", metadata.IdentifierQuery{Kind: "films", ID: "f-001", Namespace: "imdb"}); err == nil {
		t.Fatal("undeclared identifier route")
	}
	if _, err = p.Details(ctx, "", MetadataSelection{Kind: "films", ID: "f-001"}); err == nil {
		t.Fatal("undeclared video links accepted")
	}
	if _, err = p.Artwork(ctx, "", "ve:k-abc123"); err == nil {
		t.Fatal("undeclared thumbnail fetched")
	}
}

// Only the declared form is accepted: declared address plus a key, and the
// thumbnail of that same key.
func TestDeclaredTrailer(t *testing.T) {
	v := &f.VideoLinks{Watch: "https://videos.exemple.invalid/voir?v=", Ref: "ve", Thumbnails: "vignettes", ThumbnailPath: "/{key}/vignette.jpg"}
	good := video.Trailer{Name: "Bande-annonce", URL: v.Watch + "k-1", Thumbnail: "ve:k-1"}
	if got, ok := declaredTrailer(v, good); !ok || got.URL != good.URL || got.Thumbnail != "ve:k-1" {
		t.Fatal("declared trailer refused", got)
	}
	for name, trailer := range map[string]video.Trailer{
		"other site":      {Name: "x", URL: "https://ailleurs.invalid/voir?v=k-1"},
		"extra query":     {Name: "x", URL: v.Watch + "k-1&autoplay=1"},
		"empty key":       {Name: "x", URL: v.Watch},
		"other thumbnail": {Name: "x", URL: v.Watch + "k-1", Thumbnail: "ve:k-2"},
		"path thumbnail":  {Name: "x", URL: v.Watch + "k-1", Thumbnail: "/affiches/a.jpg"},
		"no name":         {Name: " ", URL: v.Watch + "k-1"},
	} {
		if _, ok := declaredTrailer(v, trailer); ok {
			t.Fatal("accepted:", name)
		}
	}
	if _, ok := declaredTrailer(nil, good); ok {
		t.Fatal("trailer without declaration")
	}
	// Key in a path segment.
	path := &f.VideoLinks{Watch: "https://videos.exemple.invalid/voir/", Ref: "ve"}
	if got, ok := declaredTrailer(path, video.Trailer{Name: "x", URL: path.Watch + "k-1"}); !ok || got.URL != "https://videos.exemple.invalid/voir/k-1" {
		t.Fatal("path form refused", got)
	}
}

// Review of 0.0.108 (#8): a module key can never change the declared scheme
// or host, neither through the format (ambiguous templates refused) nor, as
// a second barrier, in the adapter for a template that escaped it.
func TestTrailerKeepsDeclaredHost(t *testing.T) {
	m := exampleManifest(t, "1.0.0")
	m.Provider.Videos.Watch = "https://videos.exemple.invalid"
	if err := f.ValidateGeneric(m, version); err == nil {
		t.Fatal("ambiguous watch template accepted")
	}
	for _, watch := range []string{"https://videos.exemple.invalid", "https://videos.exemple.invalid:", "https://videos.exemple.invalid/voir"} {
		guest := video.Trailer{Name: "Trailer", URL: watch + "evil"}
		got, ok := declaredTrailer(&f.VideoLinks{Watch: watch, Ref: "ve"}, guest)
		if !ok {
			continue
		}
		declared, _ := url.Parse(watch)
		actual, err := url.Parse(got.URL)
		if err != nil || actual.Scheme != declared.Scheme || actual.Host != declared.Host {
			t.Fatalf("key changes declared origin: declared=%s accepted=%s", watch, got.URL)
		}
	}
	if _, ok := declaredTrailer(&f.VideoLinks{Watch: "https://videos.exemple.invalid", Ref: "ve"}, video.Trailer{Name: "x", URL: "https://videos.exemple.invalidevil"}); ok {
		t.Fatal("host extended by the key")
	}
}
