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
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// storageSource serves the example's image origin, which redirects to the
// declared mirror, which redirects to one of its storage hosts (like Cover
// Art Archive → archive.org → ia….us.archive.org), or to look-alike hosts.
type storageSource struct {
	mu       sync.Mutex
	requests []string
}

func (s *storageSource) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL.String())
	s.mu.Unlock()
	moved := func(to string) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {to}}, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
	}
	path := r.URL.Path
	switch {
	case r.URL.Host == "images.exemple.invalid":
		// /affiches/<next> → the mirror, which sends to <next>.
		return moved(mirror + "/vers" + strings.TrimPrefix(path, "/affiches"))
	case r.URL.Host == "miroir.exemple.invalid":
		targets := map[string]string{
			"/vers/stockage.jpg": "https://ia800100.us.miroir.exemple.invalid/1/f.jpg",
			"/vers/sosie.jpg":    "https://fauxmiroir.exemple.invalid/f.jpg",
			"/vers/suffixe.jpg":  "https://miroir.exemple.invalid.attaque.invalid/f.jpg",
			"/vers/ailleurs.jpg": "https://x.autre.exemple.invalid/f.jpg",
			"/vers/port.jpg":     "https://ia1.miroir.exemple.invalid:8443/f.jpg",
			"/vers/clair.jpg":    "http://ia1.miroir.exemple.invalid/f.jpg",
			"/vers/boucle.jpg":   "https://ia1.miroir.exemple.invalid/boucle.jpg",
			"/vers/rebond.jpg":   "https://ia1.miroir.exemple.invalid/rebond.jpg",
			"/vers/parent.jpg":   "https://ia1.miroir.exemple.invalid/parent.jpg",
		}
		if to, ok := targets[path]; ok {
			return moved(to)
		}
	case strings.HasSuffix(r.URL.Host, ".miroir.exemple.invalid") && path == "/boucle.jpg":
		return moved("https://ia2.miroir.exemple.invalid/boucle.jpg")
	case strings.HasSuffix(r.URL.Host, ".miroir.exemple.invalid") && path == "/rebond.jpg":
		// From a declared subdomain towards an undeclared origin.
		return moved("https://autre.exemple.invalid/f.jpg")
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 6)), nil)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(bytes.NewReader(b.Bytes())), Request: r}, nil
}

func (s *storageSource) reached(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.requests, func(r string) bool { return strings.Contains(r, part) })
}

func withStorage(t *testing.T, release string) f.Manifest {
	t.Helper()
	m := withMirror(t, release)
	m.MinCore = "0.0.120"
	for i := range m.Transport.Sources {
		if m.Transport.Sources[i].ID == "images" {
			m.Transport.Sources[i].RedirectDomains = []string{"miroir.exemple.invalid"}
		}
	}
	return m
}

// E3 lot 2c (#15): a source may declare domains whose subdomains its
// redirects reach. The scope is visible, covered by the network consent and
// checked at every hop, for a provider the server does not know.
func TestDeclaredRedirectDomains(t *testing.T) {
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
	exact := signExample(t, key, withMirror(t, "1.0.0"))
	install(exact, "")
	p := c.provider("exemple").(*genericProvider)
	source := &storageSource{}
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
	artwork := func(name string) error {
		_, err := p.Artwork(ctx, "", "/affiches/"+name)
		return err
	}
	// The exact mirror origin does not cover its subdomains.
	if err := artwork("stockage.jpg"); err == nil || source.reached("ia800100.") {
		t.Fatal("storage host reached with an exact origin only", err)
	}

	// Turning the exact origin into a set of subdomains is a widening: the
	// preview shows the scope and asks for consent, the installation
	// withdraws the consent of that source, nothing reaches a storage host
	// before a new grant.
	scoped := signExample(t, key, withStorage(t, "1.1.0"))
	w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/preview", scoped.Archive, "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"consentNeeded":true`) || !strings.Contains(w.Body.String(), "*.miroir.exemple.invalid") {
		t.Fatal("preview", w.Code, w.Body.String())
	}
	install(scoped, exact.Checksum)
	if err := artwork("stockage.jpg"); !errors.Is(err, errSourceAccessDenied) || source.reached("ia800100.") {
		t.Fatal("subdomains used under the old consent", err)
	}
	if !slices.Contains(p.Info().NetworkHosts, "*.miroir.exemple.invalid") || !strings.Contains(p.ServiceAccess().services[0].Description, "*.miroir.exemple.invalid") {
		t.Fatal("subdomain scope hidden from the administrator", p.Info().NetworkHosts)
	}
	grant()
	if err := artwork("stockage.jpg"); err != nil || !source.reached("ia800100.us.miroir.exemple.invalid") {
		t.Fatal("declared storage host", err)
	}
	// Every hop is checked: look-alike names, an undeclared domain, a port, a
	// downgrade to http, a loop and a hop from a subdomain to another origin.
	for _, name := range []string{"sosie.jpg", "suffixe.jpg", "ailleurs.jpg", "port.jpg", "clair.jpg", "boucle.jpg", "rebond.jpg"} {
		if err := artwork(name); err == nil {
			t.Fatal("redirect accepted", name)
		}
	}
	for _, host := range []string{"fauxmiroir.", "attaque.invalid", "autre.exemple.invalid", ":8443", "http://"} {
		if source.reached(host) {
			t.Fatal("undeclared destination reached", host, source.requests)
		}
	}
	// The initial call stays on the base address.
	images, _ := withStorage(t, "1.0.0").Transport.Source("images")
	call, err := p.genericSourceCall(images, "/affiches/stockage.jpg", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	call.URL = "https://ia1.miroir.exemple.invalid/f.jpg"
	if _, _, err = fetchProviderHTTP(ctx, call); err == nil {
		t.Fatal("subdomain reached directly")
	}
	// Consent withdrawal stops it; restoring the exact-origin version narrows
	// access and keeps the consent, without the storage hosts.
	state, err := p.ServiceAccess().read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.ServiceAccess().apply(ctx, authorization.Patch{Revision: &state.Revision}); err != nil {
		t.Fatal(err)
	}
	if err := artwork("stockage.jpg"); !errors.Is(err, errProviderAccessDenied) {
		t.Fatal("withdrawn consent", err)
	}
	grant()
	if w := rollbackExample(t, h, token, scoped.Checksum, exact.Checksum); w != 204 {
		t.Fatal("rollback", w)
	}
	if err := artwork("stockage.jpg"); err == nil || errors.Is(err, errProviderAccessDenied) {
		t.Fatal("restored version", err)
	}
}

func rollbackExample(t *testing.T, h http.Handler, token, from, to string) int {
	t.Helper()
	return call(t, h, "POST", "/api/v1/provider-packages/exemple/rollback", token, map[string]string{"checksum": from, "previousChecksum": to}).Code
}

// Consent comparison and minimum core of redirect domains.
func TestRedirectDomainWidening(t *testing.T) {
	exact, scoped := withMirror(t, "1.0.0"), withStorage(t, "1.1.0")
	if !networkWidened(exact, scoped) {
		t.Fatal("subdomains of a known origin kept the consent")
	}
	if networkWidened(scoped, withStorage(t, "1.0.0")) || networkWidened(scoped, exact) {
		t.Fatal("same or narrower scope withdrew the consent")
	}
	moved := withStorage(t, "1.1.0")
	for i := range moved.Transport.Sources {
		s := &moved.Transport.Sources[i]
		if s.ID == "images" {
			s.RedirectDomains = nil
		} else if s.ID == "vignettes" {
			s.Redirects, s.RedirectDomains = []string{mirror}, []string{"miroir.exemple.invalid"}
		}
	}
	if moved.Transport.Validate(moved.Settings) != nil {
		t.Fatal("moved declaration invalid")
	}
	if !networkWidened(scoped, moved) {
		t.Fatal("scope moved to another source kept the consent")
	}
	old := withStorage(t, "1.0.0")
	old.MinCore = "0.0.119"
	if f.ValidateGeneric(old, version) == nil {
		t.Fatal("redirect domains accepted below their minimum core")
	}
	if f.ValidateGeneric(withStorage(t, "1.0.0"), version) != nil {
		t.Fatal("redirect domains refused", f.ValidateGeneric(withStorage(t, "1.0.0"), version))
	}
}
