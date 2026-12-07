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
	music "mosaune/extensionkit/capabilities/musiccatalog/v1"
	f "mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// The E3 lot 2c music demonstration provider: the real WASM module and the
// manifest from extension-kit/examples/music-provider, signed here with a
// test key. No server code names this provider.
const musicExampleModule = "org.exemple.music-provider"

func musicExampleManifest(t *testing.T, release string) f.Manifest {
	t.Helper()
	raw, err := os.ReadFile("../extension-kit/examples/music-provider/manifest.json")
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

func signMusicExample(t *testing.T, key ed25519.PrivateKey, m f.Manifest) f.Package {
	t.Helper()
	code, err := os.ReadFile("../extension-kit/examples/music-provider/module-" + m.Descriptor.Version + ".wasm")
	if err != nil {
		t.Fatal("build the music demonstration provider first (node scripts/project.mjs check)", err)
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

// musicSource is the local fictional music source and its image origins.
type musicSource struct {
	mu       sync.Mutex
	requests []string
}

func (s *musicSource) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL.String())
	s.mu.Unlock()
	reply := func(status int, body string, header http.Header) (*http.Response, error) {
		if header == nil {
			header = http.Header{"Content-Type": {"application/json"}}
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	jpg := func() (*http.Response, error) {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 5, 5)), nil)
		return reply(200, b.String(), http.Header{"Content-Type": {"image/jpeg"}})
	}
	// A release type named by the module only, and one it cannot present.
	kinds := map[string]string{"e-1": `,"type":"Pièce sonore","formes":["Enregistrement de terrain"]`, "e-9": `,"type":"` + strings.Repeat("x", 41) + `"`}
	edition := func(ref, title string, cover bool) string {
		return `{"ref":"` + ref + `","titre":"` + title + `","artiste":"Camille Exemple","annee":2020,"date":"2020-05-01","edition":"CD, 2020","pochette":` + map[bool]string{true: "true", false: "false"}[cover] + kinds[ref] + `,"artistes":[{"ref":"a-1","nom":"Camille Exemple"}]}`
	}
	q := r.URL.Query()
	switch r.URL.Host + r.URL.Path {
	case "pochettes.exemple.invalid/editions/e-1/face.jpg":
		// The cover source redirects to its declared mirror.
		return reply(302, "", http.Header{"Location": {"https://miroir-pochettes.exemple.invalid/e-1.jpg"}})
	case "miroir-pochettes.exemple.invalid/e-1.jpg", "portraits.exemple.invalid/a-1.jpg":
		return jpg()
	case "musique.exemple.invalid/api/recherche":
		if q.Get("texte") == "" || q.Get("langue") == "" {
			return reply(400, `{}`, nil)
		}
		if q.Get("texte") == "invalide" {
			return reply(200, `{"pages":1,"editions":[`+edition("e-9", "Mal présentée", false)+`]}`, nil)
		}
		return reply(200, `{"pages":2,"editions":[`+edition("e-1", "Lumière fictive", true)+`,`+edition("../x", "Ignorée", false)+`]}`, nil)
	case "musique.exemple.invalid/api/correspondance":
		if q.Get("titre") != "Lumière fictive" || q.Get("artiste") != "Camille Exemple" {
			return reply(200, `{"pages":1,"editions":[]}`, nil)
		}
		return reply(200, `{"pages":1,"editions":[`+edition("e-1", "Lumière fictive", true)+`]}`, nil)
	case "musique.exemple.invalid/api/editions/e-1":
		return reply(200, `{"ref":"e-1","titre":"Lumière fictive","artiste":"Camille Exemple","annee":2020,"date":"2020-05-01","edition":"CD, 2020","pochette":true,"type":"Pièce sonore","formes":["Enregistrement de terrain"],"artistes":[{"ref":"a-1","nom":"Camille Exemple","role":"Interprète"}],"pistes":[{"ref":"p-1","titre":"Aube","disque":1,"numero":1,"duree":215,"artistes":[{"ref":"a-1","nom":"Camille Exemple"}]},{"ref":"p-2","titre":"Midi","disque":1,"numero":2,"duree":198}]}`, nil)
	case "musique.exemple.invalid/api/editions/e-1/similaires":
		return reply(200, `{"pages":1,"editions":[`+edition("e-2", "Ombre fictive", false)+`]}`, nil)
	case "musique.exemple.invalid/api/artistes/a-1/sorties":
		if q.Get("depuis") == "" {
			return reply(400, `{}`, nil)
		}
		return reply(200, `{"pages":1,"editions":[`+edition("e-3", "Demain fictif", false)+`]}`, nil)
	case "musique.exemple.invalid/api/artistes/a-1":
		return reply(200, `{"nom":"Camille Exemple","detail":"Artiste fictive","portrait":true,"pages":1,"editions":[`+edition("e-1", "Lumière fictive", true)+`]}`, nil)
	case "musique.exemple.invalid/api/artistes/a-1/portrait":
		return reply(200, `{"fichier":"https://portraits.exemple.invalid/a-1.jpg","auteur":"Photographe fictif","licence":"CC BY 4.0","page":"https://portraits.exemple.invalid/a-1"}`, nil)
	case "musique.exemple.invalid/api/artistes":
		return reply(200, `{"artistes":[{"ref":"a-1","nom":"Camille Exemple"},{"ref":"BAD REF","nom":"Ignorée"}]}`, nil)
	}
	if strings.HasSuffix(r.URL.Host, ".exemple.invalid") {
		return reply(404, `{}`, nil)
	}
	return nil, errors.New("undeclared host reached")
}

func (s *musicSource) seen(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.requests {
		if strings.Contains(r, part) {
			return true
		}
	}
	return false
}

// E3 lot 2c (owner decision of 4 December 2026, way A): a music provider
// unknown to the server is installed from its signed package through the
// normal routes, granted network access, then searched, matched and read
// (edition with tracks, similar editions, upcoming shelf of an artist, artist
// profile with a credited photo, artist identification) through the generic
// adapter, against a local fictional source.
func TestGenericMusicProvider(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video,music")
	first := signMusicExample(t, key, musicExampleManifest(t, "1.0.0"))
	w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/preview", first.Archive, "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"provider":"musique-exemple"`) || !strings.Contains(w.Body.String(), "miroir-pochettes.exemple.invalid") {
		t.Fatal("preview", w.Code, w.Body.String())
	}
	checkPreviewFacts(t, "new-provider", w.Body.Bytes())
	if w = uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal("install", w.Code, w.Body.String())
	}
	p, ok := c.provider("musique-exemple").(*genericProvider)
	if !ok {
		t.Fatal("provider not composed")
	}
	if providerEnabled(p) {
		t.Fatal("a new provider must start paused, as its preview announced")
	}
	source := &musicSource{}
	p.client.Transport = source
	if info := p.Info(); len(info.Kinds) != 1 || info.Kinds[0] != "music" || info.Name != "Musique d’exemple" {
		t.Fatal("declared identity", info)
	}
	browse := func(body map[string]any) *httptest.ResponseRecorder {
		return call(t, h, "POST", "/api/v1/discovery/browse", token, body)
	}
	search := map[string]any{"provider": "musique-exemple", "kind": "music", "query": "Lumière", "page": 1}
	// Paused, then refused before any request until access is granted.
	if w = browse(search); w.Code == 200 || len(source.requests) != 0 {
		t.Fatal("paused provider searched", w.Code, w.Body.String())
	}
	if w = call(t, h, "PUT", "/api/v1/metadata/providers/musique-exemple/state", token, map[string]bool{"enabled": true}); w.Code != 200 {
		t.Fatal("enable", w.Code, w.Body.String())
	}
	if w = browse(search); w.Code == 200 || len(source.requests) != 0 {
		t.Fatal("network used without consent", w.Code, w.Body.String())
	}
	access := "/api/v1/extensions/" + musicExampleModule + "/authorizations"
	var state authorization.State
	if w = call(t, h, "GET", access, token, nil); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil {
		t.Fatal("access", w.Code, w.Body.String())
	}
	if w = call(t, h, "PUT", access, token, map[string]any{"revision": state.Revision, "granted": state.Requested, "sources": declaredSources(t, h, access, token)}); w.Code != 204 {
		t.Fatal("grant", w.Code, w.Body.String())
	}

	// Search through the discovery route: invalid identifiers are dropped by
	// the module, the language comes from the declared setting.
	var page struct {
		Items []discoveryWork `json:"items"`
		Pages int             `json:"pages"`
	}
	if w = browse(search); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].Metadata.ProviderID != "e-1" || page.Items[0].Metadata.Provider != "musique-exemple" || page.Pages != 2 || !source.seen("langue=fr-FR") {
		t.Fatal("search", w.Code, w.Body.String())
	}
	// The module's own release type reaches the list; a list item is not a
	// full edition: no tracks, no detail version (#15).
	listed := page.Items[0].Metadata
	if pr := listed.Presentation; pr == nil || pr.Label != "Pièce sonore" || len(pr.Keywords) != 1 || pr.Preview == nil || pr.Preview.AspectRatio != 1 || listed.DetailVersion != 0 || len(listed.Tracks) != 0 {
		t.Fatal("listed edition", listed)
	}
	seed := page.Items[0].ID
	// Opening it loads the edition with its tracks and keeps its presentation.
	if w = call(t, h, "GET", "/api/v1/discovery/works/"+seed, token, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"title":"Aube"`) || !strings.Contains(w.Body.String(), `"detailVersion":1`) || !strings.Contains(w.Body.String(), `"label":"Pièce sonore"`) {
		t.Fatal("opened edition", w.Code, w.Body.String())
	}
	// A presentation outside the contract is refused with the whole result.
	if w = browse(map[string]any{"provider": "musique-exemple", "kind": "music", "query": "invalide", "page": 1}); w.Code == 200 {
		t.Fatal("invalid presentation accepted", w.Body.String())
	}
	// Similar editions from a remembered edition.
	if w = browse(map[string]any{"provider": "musique-exemple", "kind": "music", "seed": seed, "page": 1}); w.Code != 200 || !strings.Contains(w.Body.String(), "Ombre fictive") {
		t.Fatal("similar", w.Code, w.Body.String())
	}
	// Edition with its tracks, and its cover through the declared mirror.
	md, err := p.Details(ctx, "", MetadataSelection{Kind: "music", ID: "e-1"})
	if err != nil || md.Title != "Lumière fictive" || md.Artist != "Camille Exemple" || len(md.Tracks) != 2 || md.Tracks[0].Duration != 215 || md.Tracks[0].Artists[0].ID != "a-1" || md.DetailVersion != 1 || md.ArtworkRef != "visual:pochette/e-1" || md.Provider != "musique-exemple" {
		t.Fatal("release", err, md)
	}
	if data, err := p.Artwork(ctx, "", md.ArtworkRef); err != nil || len(data) == 0 || !source.seen("miroir-pochettes.exemple.invalid/e-1.jpg") {
		t.Fatal("cover", err)
	}
	if _, err = p.Artwork(ctx, "", "visual:pochette/e-9"); !errors.Is(err, errVisualMissing) {
		t.Fatal("missing cover", err)
	}
	// Album matching: by title and artist, by identifier, by a link the
	// module recognises; anything else is refused before the source.
	match := func(body map[string]any) *httptest.ResponseRecorder {
		return call(t, h, "POST", "/api/v1/music/matches/musique-exemple", token, body)
	}
	if w = match(map[string]any{"title": "Lumière fictive", "artist": "Camille Exemple"}); w.Code != 200 || !strings.Contains(w.Body.String(), `"providerId":"e-1"`) {
		t.Fatal("match", w.Code, w.Body.String())
	}
	for _, id := range []string{"e-1", "https://musique.exemple.invalid/edition/e-1"} {
		if w = match(map[string]any{"id": id}); w.Code != 200 || !strings.Contains(w.Body.String(), `"title":"Aube"`) {
			t.Fatal("match by identifier", id, w.Code, w.Body.String())
		}
	}
	for _, id := range []string{"https://ailleurs.invalid/edition/e-1", "https://musique.exemple.invalid/autre/e-1"} {
		if w = match(map[string]any{"id": id}); w.Code != 400 {
			t.Fatal("foreign link accepted", id, w.Code, w.Body.String())
		}
	}
	// Upcoming releases of a selected artist.
	if w = call(t, h, "POST", "/api/v1/shelves", token, map[string]string{"provider": "musique-exemple", "kind": "music", "shelf": "a-venir", "artist": "a-1"}); w.Code != 200 || !strings.Contains(w.Body.String(), "Demain fictif") {
		t.Fatal("shelf", w.Code, w.Body.String())
	}
	// Artist profile with the credited photo read by the module.
	var profile PersonProfile
	if w = call(t, h, "GET", "/api/v1/people/musique-exemple/a-1", token, nil); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &profile) != nil {
		t.Fatal("profile", w.Code, w.Body.String())
	}
	if profile.Name != "Camille Exemple" || profile.ImageCredit != "Photographe fictif" || profile.ImageLicense != "CC BY 4.0" || profile.ImageSource != "https://portraits.exemple.invalid/a-1" || !strings.HasPrefix(profile.Image, assetURL("musique-exemple", "visual:portrait/a-1")+"&image=") || len(profile.Works) != 1 {
		t.Fatal("profile content", w.Body.String())
	}
	// Artist identification.
	if w = call(t, h, "GET", profile.Image, token, nil); w.Code != 200 || w.Body.Len() == 0 {
		t.Fatal("credited portrait", w.Code)
	}
	if w = call(t, h, "POST", "/api/v1/people/musique-exemple/resolve", token, map[string]string{"name": "Camille"}); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"a-1"`) || strings.Contains(w.Body.String(), "BAD REF") {
		t.Fatal("artists", w.Code, w.Body.String())
	}
	// The video adapter's functions stay closed to this package, and its
	// functions to video kinds.
	if _, err = p.Search(ctx, "", MetadataQuery{Kind: "films", Title: "Lumière"}); err == nil {
		t.Fatal("music provider searched films")
	}
	if !p.validImage("/editions/e-1/face.jpg") {
		t.Fatal("declared cover source refused")
	}

	// An update that no longer declares profiles and matches: they are
	// refused, without request.
	narrowed := musicExampleManifest(t, "1.1.0")
	narrowed.Provider.Music = []string{"link"}
	next := signMusicExample(t, key, narrowed)
	if w = uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", next.Archive, next.Checksum, first.Checksum); w.Code != 201 {
		t.Fatal("update", w.Code, w.Body.String())
	}
	source.mu.Lock()
	source.requests = nil
	source.mu.Unlock()
	if w = call(t, h, "GET", "/api/v1/people/musique-exemple/a-1", token, nil); w.Code != 404 {
		t.Fatal("undeclared profile", w.Code, w.Body.String())
	}
	if w = match(map[string]any{"title": "Lumière fictive"}); w.Code != 400 || !strings.Contains(w.Body.String(), "ne propose pas la recherche par album") {
		t.Fatal("undeclared match", w.Code, w.Body.String())
	}
	if _, err = p.ResolveArtist(ctx, "Camille"); !errors.Is(err, errGenericUndeclared) || len(source.requests) != 0 {
		t.Fatal("undeclared artists", err, source.requests)
	}
}

// Declaration rules for music packages.
func TestGenericMusicDeclaration(t *testing.T) {
	valid := musicExampleManifest(t, "1.0.0")
	valid.CodeSHA256 = strings.Repeat("0", 64)
	if err := f.ValidateGeneric(valid, version); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*f.Manifest){
		"old core":         func(m *f.Manifest) { m.MinCore = "0.0.116" },
		"mixed kinds":      func(m *f.Manifest) { m.Provider.Kinds = []string{"music", "films"} },
		"unknown op":       func(m *f.Manifest) { m.Provider.Music = []string{"posters"} },
		"duplicate op":     func(m *f.Manifest) { m.Provider.Music = []string{"match", "match"} },
		"video catalogue":  func(m *f.Manifest) { m.Provider.Catalogue = []string{"profile"} },
		"video capability": func(m *f.Manifest) { m.Descriptor.Capabilities[1] = "metadata.search.v1" },
		"no capability":    func(m *f.Manifest) { m.Descriptor.Capabilities = m.Descriptor.Capabilities[:1] },
	} {
		m := musicExampleManifest(t, "1.0.0")
		m.CodeSHA256 = valid.CodeSHA256
		mutate(&m)
		if f.ValidateGeneric(m, version) == nil {
			t.Fatal("accepted:", name)
		}
	}
	// A video package cannot declare music operations.
	video := exampleManifest(t, "1.0.0")
	video.CodeSHA256 = valid.CodeSHA256
	video.Provider.Music = []string{"match"}
	if f.ValidateGeneric(video, version) == nil {
		t.Fatal("music operations on a video package")
	}
	// Contract: results are checked against the query.
	q := music.Query{ID: "e-1", Language: "fr-FR", Page: 1}
	if (music.Result{Page: 1, Pages: 1, Releases: []music.Release{{ID: "e-2", Title: "Autre"}}}).Validate(music.OpRelease, q) == nil {
		t.Fatal("release of another identifier accepted")
	}
}
