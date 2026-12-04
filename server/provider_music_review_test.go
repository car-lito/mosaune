package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mosaune/extensionkit/authorization"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Regression tests of the 0.0.117 review (#11, #12, #13), built on the
// reproductions of the review: the music example package really installed
// through the routes, a test key and a fictional transport.

type musicReviewInstall struct {
	c     *catalog
	h     http.Handler
	token string
	p     *genericProvider
	key   ed25519.PrivateKey
	last  string
}

func installMusicReview(t *testing.T, ops []string) *musicReviewInstall {
	t.Helper()
	c, _ := testCatalog(t)
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "review test", Key: pub}} }
	h, token := handlerFor(t, c, "video,music")
	m := musicExampleManifest(t, "1.0.0")
	m.Provider.Music = ops
	pack := signMusicExample(t, key, m)
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	p := c.provider("musique-exemple").(*genericProvider)
	ctx := context.Background()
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
	return &musicReviewInstall{c: c, h: h, token: token, p: p, key: key, last: pack.Checksum}
}

// update installs version 1.1.0 with these operations.
func (i *musicReviewInstall) update(t *testing.T, ops []string) string {
	t.Helper()
	m := musicExampleManifest(t, "1.1.0")
	m.Provider.Music = ops
	pack := signMusicExample(t, i.key, m)
	if w := uploadArchive(t, i.h, i.token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, i.last); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	previous := i.last
	i.last = pack.Checksum
	return previous
}

func (i *musicReviewInstall) info(t *testing.T) ProviderInfo {
	t.Helper()
	w := call(t, i.h, "GET", "/api/v1/metadata/providers", i.token, nil)
	var infos []ProviderInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &infos) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, info := range infos {
		if info.ID == "musique-exemple" {
			return info
		}
	}
	t.Fatal("provider absent")
	return ProviderInfo{}
}

// #11: the announcement follows the installed package's declarations, and
// the public routes agree with it, after update and restoration too.
func TestMusicAnnouncedCapabilities(t *testing.T) {
	cases := []struct {
		ops     []string
		modes   []string
		artists bool
	}{
		{nil, []string{"id"}, false},
		{[]string{"profile"}, []string{"id"}, false},
		{[]string{"match"}, []string{"title", "id"}, false},
		{[]string{"link"}, []string{"id", "link"}, false},
		{[]string{"artists"}, []string{"id"}, false}, // identification is offered with profiles only
		{[]string{"profile", "artists"}, []string{"id"}, true},
		{[]string{"match", "link", "profile", "artists"}, []string{"title", "id", "link"}, true},
	}
	for _, tc := range cases {
		i := installMusicReview(t, tc.ops)
		source := &musicSource{}
		i.p.client.Transport = source
		check := func(when string, modes []string, artists bool) {
			t.Helper()
			info := i.info(t)
			if !slices.Equal(info.AlbumMatchModes, modes) || !info.AlbumMatches || info.ResolveArtists != artists {
				t.Fatalf("%v %s: modes=%v albumMatches=%v resolveArtists=%v", tc.ops, when, info.AlbumMatchModes, info.AlbumMatches, info.ResolveArtists)
			}
			source.mu.Lock()
			source.requests = nil
			source.mu.Unlock()
			byTitle := call(t, i.h, "POST", "/api/v1/music/matches/musique-exemple", i.token, map[string]string{"title": "Lumière fictive", "artist": "Camille Exemple"})
			if slices.Contains(modes, "title") != (byTitle.Code == 200) || byTitle.Code != 200 && (byTitle.Code != 400 || len(source.requests) != 0) {
				t.Fatalf("%v %s: title match %d %s", tc.ops, when, byTitle.Code, byTitle.Body.String())
			}
			if w := call(t, i.h, "POST", "/api/v1/music/matches/musique-exemple", i.token, map[string]string{"id": "e-1"}); w.Code != 200 {
				t.Fatalf("%v %s: identifier match %d %s", tc.ops, when, w.Code, w.Body.String())
			}
			link := call(t, i.h, "POST", "/api/v1/music/matches/musique-exemple", i.token, map[string]string{"id": "https://musique.exemple.invalid/edition/e-1"})
			if slices.Contains(modes, "link") != (link.Code == 200) || link.Code != 200 && link.Code != 400 {
				t.Fatalf("%v %s: link match %d %s", tc.ops, when, link.Code, link.Body.String())
			}
			resolve := call(t, i.h, "POST", "/api/v1/people/musique-exemple/resolve", i.token, map[string]string{"name": "Camille"})
			if artists != (resolve.Code == 200) || resolve.Code != 200 && resolve.Code != 404 {
				t.Fatalf("%v %s: resolve %d %s", tc.ops, when, resolve.Code, resolve.Body.String())
			}
		}
		check("installed", tc.modes, tc.artists)
		// An update declaring everything, then the restoration of this version.
		previous := i.update(t, []string{"match", "link", "profile", "artists"})
		check("updated", []string{"title", "id", "link"}, true)
		if w := call(t, i.h, "POST", "/api/v1/provider-packages/musique-exemple/rollback", i.token, map[string]string{"checksum": i.last, "previousChecksum": previous}); w.Code != 204 {
			t.Fatal("rollback", w.Code, w.Body.String())
		}
		check("restored", tc.modes, tc.artists)
	}
}

// review117Source serves a portrait whose image and credit change together
// between two answers, and an artist whose identifier is "music".
type review117Source struct {
	base    musicSource
	mu      sync.Mutex
	second  bool
	broken  bool
	block   chan struct{}
	started chan struct{}
}

func (s *review117Source) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(body []byte, contentType string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	}
	s.mu.Lock()
	second, broken, block, started := s.second, s.broken, s.block, s.started
	s.mu.Unlock()
	if broken && r.URL.Host != "musique.exemple.invalid" {
		return nil, errors.New("source down")
	}
	switch {
	case r.URL.Host == "musique.exemple.invalid" && r.URL.Path == "/api/artistes/music/sorties":
		return reply([]byte(`{"pages":1,"editions":[{"ref":"e-music","titre":"Artist ID music is valid"}]}`), "application/json")
	case r.URL.Host == "musique.exemple.invalid" && r.URL.Path == "/api/nouveautes":
		return reply([]byte(`{"pages":1,"editions":[{"ref":"e-new","titre":"Selected by kind"}]}`), "application/json")
	case r.URL.Host == "musique.exemple.invalid" && r.URL.Path == "/api/artistes/a-1/portrait":
		if block != nil {
			close(started)
			select {
			case <-block:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		name := "red"
		if second {
			name = "blue"
		}
		return reply([]byte(`{"fichier":"https://portraits.exemple.invalid/`+name+`.jpg","auteur":"`+name+` author","licence":"CC BY 4.0","page":"https://portraits.exemple.invalid/`+name+`"}`), "application/json")
	case r.URL.Host == "portraits.exemple.invalid":
		col := color.RGBA{R: 255, A: 255}
		if strings.Contains(r.URL.Path, "blue") {
			col = color.RGBA{B: 255, A: 255}
		}
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				img.Set(x, y, col)
			}
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, nil); err != nil {
			return nil, err
		}
		return reply(b.Bytes(), "image/jpeg")
	}
	return s.base.RoundTrip(r)
}

func (s *review117Source) set(second, broken bool) {
	s.mu.Lock()
	s.second, s.broken = second, broken
	s.mu.Unlock()
}

// colour of a served image: "red" or "blue".
func servedColour(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	if w.Code != 200 {
		t.Fatal("image", w.Code, w.Body.String())
	}
	img, err := jpeg.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	red, _, blue, _ := img.At(0, 0).RGBA()
	if blue > red {
		return "blue"
	}
	return "red"
}

func pinnedCount(t *testing.T, c *catalog) int {
	t.Helper()
	var n int
	if err := c.db.QueryRow(`SELECT count(*) FROM provider_cache WHERE key LIKE 'visual-image:v2:pinned:%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// #12: the credit shown always describes the image served.
func TestMusicPortraitCreditMatchesServedImage(t *testing.T) {
	i := installMusicReview(t, []string{"profile"})
	source := &review117Source{}
	i.p.client.Transport = source
	profile := func() PersonProfile {
		t.Helper()
		w := call(t, i.h, "GET", "/api/v1/people/musique-exemple/a-1", i.token, nil)
		var out PersonProfile
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return out
	}
	// The review's reproduction: the source changes after the profile.
	first := profile()
	if first.ImageCredit != "red author" {
		t.Fatal(first)
	}
	source.set(true, false)
	if c := servedColour(t, call(t, i.h, "GET", first.Image, i.token, nil)); c != "red" {
		t.Fatalf("profile credits %q, image served is %s", first.ImageCredit, c)
	}
	// The shared cache of the mutable reference already holds the red image:
	// a new profile shows the blue image with the blue credit.
	mutable := assetURL("musique-exemple", "visual:portrait/a-1")
	source.set(false, false)
	if c := servedColour(t, call(t, i.h, "GET", mutable, i.token, nil)); c != "red" {
		t.Fatal("cache fill", c)
	}
	source.set(true, false)
	second := profile()
	if second.ImageCredit != "blue author" || second.ImageSource != "https://portraits.exemple.invalid/blue" || second.Image == first.Image {
		t.Fatal("new credit", second)
	}
	if c := servedColour(t, call(t, i.h, "GET", second.Image, i.token, nil)); c != "blue" {
		t.Fatalf("profile credits %q, image served is %s", second.ImageCredit, c)
	}
	// Second load while the source is down: the same stored image.
	source.set(true, true)
	if c := servedColour(t, call(t, i.h, "GET", second.Image, i.token, nil)); c != "blue" {
		t.Fatal("second load", c)
	}
	if c := servedColour(t, call(t, i.h, "GET", first.Image, i.token, nil)); c != "red" {
		t.Fatal("first image", c)
	}
	// A stored image is served only for the reference that produced it, and
	// an unknown image is never replaced by a new run.
	for _, bad := range []string{
		assetURL("musique-exemple", "visual:portrait/a-2") + "&image=" + strings.TrimPrefix(second.Image, mutable+"&image="),
		mutable + "&image=" + strings.Repeat("0", 64),
		mutable + "&image=nothex",
	} {
		if w := call(t, i.h, "GET", bad, i.token, nil); w.Code != 404 {
			t.Fatal("image served", bad, w.Code)
		}
	}
	// The source is down for the photo: the profile stays usable, without
	// image nor credit.
	if p := profile(); p.Image != "" || p.ImageCredit != "" {
		t.Fatal("profile without photo", p)
	}
	// Interrupted during the photo workflow: nothing is stored.
	source.set(false, false)
	before := pinnedCount(t, i.c)
	source.mu.Lock()
	source.block, source.started = make(chan struct{}), make(chan struct{})
	started := source.started
	source.mu.Unlock()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- call(t, i.h, "GET", "/api/v1/people/musique-exemple/a-1", i.token, nil) }()
	select {
	case <-started:
	case <-time.After(time.Minute):
		t.Fatal("portrait request never reached")
	}
	if err := i.p.setProviderEnabled(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	var w *httptest.ResponseRecorder
	select {
	case w = <-done:
	case <-time.After(time.Minute):
		t.Fatal("profile not stopped")
	}
	source.mu.Lock()
	close(source.block)
	source.block = nil
	source.mu.Unlock()
	if w.Code == 200 || pinnedCount(t, i.c) != before {
		t.Fatal("interrupted profile", w.Code, w.Body.String(), pinnedCount(t, i.c), before)
	}
}

// #13: the selector's meaning comes from the shelf declaration, never from
// its value; "music" is a valid artist identifier.
func TestMusicShelfSelectorFromDeclaration(t *testing.T) {
	i := installMusicReview(t, []string{"profile"})
	source := &review117Source{}
	i.p.client.Transport = source
	shelf := func(body map[string]string) *httptest.ResponseRecorder {
		return call(t, i.h, "POST", "/api/v1/shelves", i.token, body)
	}
	// The review's reproduction: an artist whose identifier is "music".
	if w := shelf(map[string]string{"provider": "musique-exemple", "kind": "music", "shelf": "a-venir", "artist": "music"}); w.Code != 200 || !strings.Contains(w.Body.String(), "Artist ID music is valid") {
		t.Fatalf("artist music: %d %s", w.Code, w.Body.String())
	}
	if w := shelf(map[string]string{"provider": "musique-exemple", "kind": "music", "shelf": "a-venir", "artist": "a-1"}); w.Code != 200 || !strings.Contains(w.Body.String(), "Demain fictif") {
		t.Fatalf("artist a-1: %d %s", w.Code, w.Body.String())
	}
	// A shelf selected by kind still works, without artist.
	if w := shelf(map[string]string{"provider": "musique-exemple", "kind": "music", "shelf": "nouveautes"}); w.Code != 200 || !strings.Contains(w.Body.String(), "Selected by kind") {
		t.Fatalf("kind shelf: %d %s", w.Code, w.Body.String())
	}
	// Called directly with an artist for a kind shelf: refused before the
	// module and the source.
	source.base.mu.Lock()
	source.base.requests = nil
	source.base.mu.Unlock()
	if _, err := i.p.Shelf(context.Background(), "", "nouveautes", "a-1"); err == nil {
		t.Fatal("artist accepted by a kind shelf")
	}
	// A shelf the installed package no longer declares is refused, by the
	// declaration of the package actually called.
	m := musicExampleManifest(t, "1.1.0")
	m.Provider.Music = []string{"profile"}
	m.Discovery.Shelves = m.Discovery.Shelves[1:]
	pack := signMusicExample(t, i.key, m)
	if w := uploadArchive(t, i.h, i.token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, i.last); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, err := i.p.Shelf(context.Background(), "", "a-venir", "music"); !errors.Is(err, errGenericUndeclared) {
		t.Fatal("undeclared shelf", err)
	}
}
