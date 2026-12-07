package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"mosaune/extensionkit/authorization"
	f "mosaune/extensionkit/packageformat"
	legacy "mosaune/extensionkit/providers/musicbrainz"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const mirror = "https://miroir.exemple.invalid"

// redirectingSource serves the example's image origin, which redirects to a
// mirror (declared or not) or to a third origin never declared.
type redirectingSource struct {
	mu       sync.Mutex
	requests []string
}

func (s *redirectingSource) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL.String())
	s.mu.Unlock()
	reply := func(status int, body []byte, header http.Header) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	}
	moved := func(to string) (*http.Response, error) {
		return reply(302, nil, http.Header{"Location": {to}})
	}
	switch r.URL.Host + r.URL.Path {
	case "images.exemple.invalid/affiches/miroir.jpg":
		return moved(mirror + "/affiches/f-001.jpg")
	case "images.exemple.invalid/affiches/ailleurs.jpg":
		return moved("https://autre.exemple.invalid/affiches/f-001.jpg")
	case "images.exemple.invalid/affiches/rebond.jpg":
		// Through the declared mirror, then towards an undeclared origin.
		return moved(mirror + "/rebond-ailleurs.jpg")
	case "miroir.exemple.invalid/rebond-ailleurs.jpg":
		return moved("https://autre.exemple.invalid/x.jpg")
	case "images.exemple.invalid/affiches/boucle.jpg", "miroir.exemple.invalid/boucle.jpg":
		if r.URL.Host == "miroir.exemple.invalid" {
			return moved("https://images.exemple.invalid/affiches/boucle.jpg")
		}
		return moved(mirror + "/boucle.jpg")
	case "images.exemple.invalid/affiches/clair.jpg":
		return moved("http://miroir.exemple.invalid/affiches/f-001.jpg")
	case "miroir.exemple.invalid/affiches/f-001.jpg", "autre.exemple.invalid/affiches/f-001.jpg", "autre.exemple.invalid/x.jpg":
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 6)), nil)
		return reply(200, b.Bytes(), http.Header{"Content-Type": {"image/jpeg"}})
	}
	return reply(404, []byte(`{}`), http.Header{"Content-Type": {"application/json"}})
}

func (s *redirectingSource) reached(host string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.requests {
		if strings.Contains(r, "://"+host+"/") {
			return true
		}
	}
	return false
}

func withMirror(t *testing.T, release string) f.Manifest {
	t.Helper()
	m := exampleManifest(t, release)
	m.MinCore = "0.0.115"
	for i := range m.Transport.Sources {
		if m.Transport.Sources[i].ID == "images" {
			m.Transport.Sources[i].Redirects = []string{mirror}
		}
	}
	return m
}

// E3 lot 2c (owner decision of 4 December 2026): redirects are declared per
// source in the versioned transport contract, checked at every hop, and
// covered by the network consent like base addresses.
func TestDeclaredRedirects(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	install := func(pack f.Package, previous string) {
		t.Helper()
		if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, previous); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	plain := exampleArchive(t, key, "1.0.0")
	install(plain, "")
	p := c.provider("exemple").(*genericProvider)
	source := &redirectingSource{}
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
	artwork := func(ref string) error {
		_, err := p.Artwork(ctx, "", ref)
		return err
	}
	// Without a declaration, a redirect towards another origin is refused.
	if err := artwork("/affiches/miroir.jpg"); err == nil || source.reached("miroir.exemple.invalid") {
		t.Fatal("undeclared redirect followed", err, source.requests)
	}

	// An update declaring the mirror: preview asks for consent, the
	// installation withdraws the consent of that source, nothing reaches the
	// mirror before a new grant.
	declared := signExample(t, key, withMirror(t, "1.1.0"))
	w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/preview", declared.Archive, "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"consentNeeded":true`) || !strings.Contains(w.Body.String(), "miroir.exemple.invalid") {
		t.Fatal("preview", w.Code, w.Body.String())
	}
	install(declared, plain.Checksum)
	if err := artwork("/affiches/miroir.jpg"); !errors.Is(err, errSourceAccessDenied) || source.reached("miroir.exemple.invalid") {
		t.Fatal("new redirect destination used under the old consent", err)
	}
	if !slices.Contains(p.Info().NetworkHosts, "miroir.exemple.invalid") || !strings.Contains(p.ServiceAccess().services[0].Description, "miroir.exemple.invalid") {
		t.Fatal("redirect destination hidden from the administrator", p.Info().NetworkHosts)
	}
	grant()
	if err := artwork("/affiches/miroir.jpg"); err != nil || !source.reached("miroir.exemple.invalid") {
		t.Fatal("declared redirect", err)
	}
	// Every hop is checked: an undeclared origin, directly or after the
	// declared mirror, a downgrade to http and a loop are refused.
	for _, ref := range []string{"/affiches/ailleurs.jpg", "/affiches/rebond.jpg", "/affiches/clair.jpg", "/affiches/boucle.jpg"} {
		if err := artwork(ref); err == nil {
			t.Fatal("redirect accepted", ref)
		}
	}
	if source.reached("autre.exemple.invalid") || slices.ContainsFunc(source.requests, func(r string) bool { return strings.HasPrefix(r, "http://") }) {
		t.Fatal("undeclared destination reached", source.requests)
	}
	// Restoring the version without the mirror narrows access: the consent is
	// kept (narrowed to the remaining destinations), and the mirror is no
	// longer followed.
	if w := call(t, h, "POST", "/api/v1/provider-packages/exemple/rollback", token, map[string]string{"checksum": declared.Checksum, "previousChecksum": plain.Checksum}); w.Code != 204 {
		t.Fatal("rollback", w.Code, w.Body.String())
	}
	if err := artwork("/affiches/miroir.jpg"); err == nil || errors.Is(err, errProviderAccessDenied) || errors.Is(err, errSourceAccessDenied) {
		t.Fatal("restored version", err)
	}
}

// Consent comparison of redirect declarations, per source.
func TestRedirectWidening(t *testing.T) {
	declared := withMirror(t, "1.0.0")
	same := withMirror(t, "1.1.0")
	if networkWidened(declared, same) || networkWidened(declared, exampleManifest(t, "1.1.0")) {
		t.Fatal("same or fewer destinations withdrew the consent")
	}
	if !networkWidened(exampleManifest(t, "1.0.0"), declared) {
		t.Fatal("new redirect destination kept the consent")
	}
	// The mirror moved to another source is a new destination for that source.
	moved := withMirror(t, "1.1.0")
	for i := range moved.Transport.Sources {
		s := &moved.Transport.Sources[i]
		if s.ID == "images" {
			s.Redirects = nil
		} else if s.ID == "vignettes" {
			s.Redirects = []string{mirror}
		}
	}
	if !networkWidened(declared, moved) {
		t.Fatal("moved redirect destination kept the consent")
	}
}

// The first request always targets the base address: a declared redirect
// origin is reachable only as a redirect hop, and the chain stays bounded.
func TestRedirectOriginsOnlyAsHops(t *testing.T) {
	m := withMirror(t, "1.0.0")
	images, _ := m.Transport.Source("images")
	source := &redirectingSource{}
	client := &http.Client{Transport: source, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
	call, err := providerSourceCall(client, &providerRateGate{}, images, "/affiches/miroir.jpg", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = fetchProviderHTTP(context.Background(), call); err != nil {
		t.Fatal("declared hop", err)
	}
	direct := call
	direct.URL = mirror + "/affiches/f-001.jpg"
	if _, _, err = fetchProviderHTTP(context.Background(), direct); err == nil {
		t.Fatal("redirect origin reached directly")
	}
	// A source with a credential cannot declare redirects.
	bad := exampleManifest(t, "1.0.0")
	bad.MinCore = "0.0.115"
	bad.Transport.Sources[0].Redirects = []string{mirror}
	if bad.Transport.Validate(bad.Settings) == nil {
		t.Fatal("redirect declared on an authenticated source")
	}
	// Older cores cannot execute the declaration.
	old := withMirror(t, "1.0.0")
	old.MinCore = "0.0.110"
	if f.ValidateGeneric(old, version) == nil {
		t.Fatal("redirects accepted below their minimum core")
	}
	// The music component keeps the host's fixed grant.
	music := legacy.Transport()
	if validateMusicTransport(music) != nil {
		t.Fatal("bundled music transport refused")
	}
	music.Sources[0].Redirects = []string{mirror}
	if validateMusicTransport(music) == nil {
		t.Fatal("music component widened its sources")
	}
}
