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
	visual "mosaune/extensionkit/capabilities/visual/v1"
	f "mosaune/extensionkit/packageformat"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// visualSource is the local fictional source of the image workflow test.
type visualSource struct {
	mu       sync.Mutex
	token    string
	requests []string
	block    chan struct{} // when set, /personnes/p-9/portrait waits
	started  chan struct{}
}

func (s *visualSource) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL.String())
	block, started := s.block, s.started
	s.mu.Unlock()
	reply := func(status int, body []byte, kind string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	}
	jpg := func() (*http.Response, error) {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 3)), nil)
		return reply(200, b.Bytes(), "image/jpeg")
	}
	switch r.URL.Host {
	case "images.exemple.invalid":
		if r.Header.Get("Authorization") != "" {
			return nil, errors.New("credential sent to the image source")
		}
		if r.URL.Path == "/portraits/p-1.jpg" || r.URL.Path == "/portraits/defaut.jpg" {
			return jpg()
		}
		return reply(404, nil, "image/jpeg")
	case "catalogue.exemple.invalid":
	default:
		return nil, errors.New("undeclared host reached")
	}
	if r.Header.Get("Authorization") != "Bearer "+s.token {
		return reply(401, []byte(`{}`), "application/json")
	}
	switch r.URL.Path {
	case "/personnes/p-1/portrait":
		return reply(200, []byte(`{"fichier":"https://images.exemple.invalid/portraits/p-1.jpg","auteur":"Camille Photo","licence":"CC BY 4.0","page":"https://images.exemple.invalid/pages/p-1"}`), "application/json")
	case "/personnes/p-3/portrait":
		return reply(200, []byte(`{"fichier":"https://images.exemple.invalid/portraits/absent.jpg"}`), "application/json")
	case "/personnes/p-4/portrait":
		return reply(200, []byte(`{"fichier":"https://autre.exemple.invalid/p.jpg"}`), "application/json")
	case "/personnes/p-9/portrait":
		if block != nil {
			close(started)
			select {
			case <-block:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return reply(200, []byte(`{}`), "application/json")
	case "/boucle":
		return reply(200, []byte(`{}`), "application/json")
	case "/lourd":
		return reply(200, []byte(`{"x":"`+strings.Repeat("a", 400<<10)+`"}`), "application/json")
	}
	return reply(404, []byte(`{}`), "application/json")
}

func (s *visualSource) count(part string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.requests {
		if strings.Contains(r, part) {
			n++
		}
	}
	return n
}

func (s *visualSource) blockNext() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.block, s.started = make(chan struct{}), make(chan struct{})
	return s.started
}

func (s *visualSource) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.block != nil {
		close(s.block)
		s.block = nil
	}
}

// waitVisual bounds a wait in these tests: a stuck workflow fails the test
// with a goroutine trace instead of blocking the whole run.
func waitVisual(t *testing.T, name string, run func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- run() }()
	select {
	case err := <-done:
		return err
	case <-time.After(time.Minute):
		buf := make([]byte, 1<<20)
		t.Fatalf("%s: workflow not stopped after one minute\n%s", name, buf[:runtime.Stack(buf, true)])
		return nil
	}
}

func withVisuals(t *testing.T, release string) f.Manifest {
	t.Helper()
	m := exampleManifest(t, release)
	m.MinCore = "0.0.116"
	m.Provider.Visuals = true
	m.Descriptor.Capabilities = append(m.Descriptor.Capabilities, visual.Capability)
	for i := range m.Transport.Sources {
		if m.Transport.Sources[i].ID == "catalogue" {
			m.Transport.Sources[i].MaxBytes = 512 << 10
		}
	}
	return m
}

// E3 lot 2c (owner decision of 4 December 2026): the multi-step image
// workflow is a common capability. A package installed through the normal
// routes and granted network access resolves "visual:" references step by
// step; the host bounds steps, bytes and duration, checks every request
// against the declared sources and stops the workflow on deactivation,
// consent withdrawal or package change.
func TestVisualWorkflow(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	first := signExample(t, key, withVisuals(t, "1.0.0"))
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	p := c.provider("exemple").(*genericProvider)
	source := &visualSource{token: "jeton-fictif-42"}
	p.client.Transport = source
	if err := p.setProviderEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	access := p.ServiceAccess()
	grant := func() {
		t.Helper()
		state, err := access.read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = access.apply(ctx, authorization.Patch{Revision: &state.Revision, Granted: state.Requested}); err != nil {
			t.Fatal(err)
		}
	}
	// Refused before any request without consent.
	if _, _, err := p.VisualImage(ctx, "visual:portrait/p-1"); !errors.Is(err, errProviderAccessDenied) || source.count("") != 0 {
		t.Fatal("workflow without consent", err)
	}
	grant()
	if w := call(t, h, "PUT", "/api/v1/extensions/"+exampleModule+"/configuration", token, map[string]any{"values": map[string]string{"jeton": source.token}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}

	// Two steps: the catalogue gives the address and the credit, then the image.
	data, credit, err := p.VisualImage(ctx, "visual:portrait/p-1")
	if err != nil || len(data) == 0 || credit.Author != "Camille Photo" || credit.License != "CC BY 4.0" || credit.Page != "https://images.exemple.invalid/pages/p-1" {
		t.Fatal("portrait", err, credit)
	}
	if kinds := p.ImageReferenceKinds("visual:portrait/p-1"); len(kinds) != 1 {
		t.Fatal("reference kinds", kinds)
	}
	if data, err = p.Artwork(ctx, "", "visual:portrait/p-1"); err != nil || len(data) == 0 {
		t.Fatal("artwork", err)
	}
	// The module chooses its fallback after a 404, JSON or image.
	for _, ref := range []string{"visual:portrait/p-2", "visual:portrait/p-3"} {
		before := source.count("/portraits/defaut.jpg")
		if data, _, err = p.VisualImage(ctx, ref); err != nil || len(data) == 0 || source.count("/portraits/defaut.jpg") != before+1 {
			t.Fatal("fallback", ref, err)
		}
	}
	// Requests outside the declared sources, their formats or their origin.
	for _, ref := range []string{"visual:portrait/p-4", "visual:ailleurs/x", "visual:json/p-1", "visual:inconnue/x"} {
		if _, _, err = p.VisualImage(ctx, ref); !errors.Is(err, errVisualRefused) {
			t.Fatal("refused step", ref, err)
		}
	}
	if source.count("autre.exemple.invalid") != 0 {
		t.Fatal("undeclared origin reached")
	}
	// Bounds: steps, cumulative bytes, total duration.
	if _, _, err = p.VisualImage(ctx, "visual:boucle/x"); !errors.Is(err, errVisualTooMany) || source.count("/boucle") != visual.MaxSteps {
		t.Fatal("steps", err, source.count("/boucle"))
	}
	if _, _, err = p.VisualImage(ctx, "visual:lourd/x"); !errors.Is(err, errVisualTooLarge) || source.count("/lourd") != 3 {
		t.Fatal("bytes", err, source.count("/lourd"))
	}
	// The deadline may expire during the module's step or during the blocked
	// request, depending on the machine's speed: both must stop the workflow.
	// Never wait for the request itself (CI cancelled on Windows, 0.0.116).
	// 1 ms expires during the module's first step, before any request.
	for _, limit := range []time.Duration{time.Millisecond, 300 * time.Millisecond} {
		genericVisualTimeout = limit
		source.blockNext()
		err = waitVisual(t, "duration", func() error {
			_, _, e := p.VisualImage(ctx, "visual:portrait/p-9")
			return e
		})
		genericVisualTimeout = 20 * time.Second
		source.release()
		if !errors.Is(err, errVisualTooLong) {
			t.Fatal("duration", limit, err)
		}
	}
	// An expiry before any request, while the engine starts (cold) or with
	// the engine already running (warm), keeps its cause: never an engine,
	// settings or context error (#14). No assumption on where 1 ns lands.
	for _, cold := range []bool{true, false} {
		if !cold { // start the engine with a successful workflow
			genericVisualTimeout = 20 * time.Second
			if _, _, err = p.VisualImage(ctx, "visual:portrait/p-1"); err != nil {
				t.Fatal("warm up", err)
			}
			p.mu.Lock()
			warm := p.engine != nil
			p.mu.Unlock()
			if !warm {
				t.Fatal("engine not running after warm up")
			}
		}
		genericVisualTimeout = time.Nanosecond
		for i := range 20 {
			if cold {
				p.closeEngine()
			}
			err = waitVisual(t, "expiry before request", func() error {
				_, _, e := p.VisualImage(ctx, "visual:portrait/p-1")
				return e
			})
			if !errors.Is(err, errVisualTooLong) {
				genericVisualTimeout = 20 * time.Second
				t.Fatal("expiry before request", cold, i, err)
			}
		}
	}
	genericVisualTimeout = 20 * time.Second
	// Without interruption, the step's own error is kept.
	if _, _, err = p.VisualImage(ctx, "visual:portrait/p-4"); !errors.Is(err, errVisualRefused) {
		t.Fatal("uninterrupted error", err)
	}
	// Invalid or undeclared references.
	for _, ref := range []string{"visual:../x", "visual:", "visual:a//b", "visual:a b"} {
		if p.validImage(ref) || p.ImageReferenceKinds(ref) != nil {
			t.Fatal("reference accepted", ref)
		}
		if _, err = p.Artwork(ctx, "", ref); err == nil {
			t.Fatal("reference fetched", ref)
		}
	}

	// Stopped, with nothing returned, by deactivation, consent withdrawal or
	// a package change during a step.
	interrupt := func(name string, change func(), want error) {
		t.Helper()
		started := source.blockNext()
		done := make(chan error, 1)
		go func() {
			_, _, e := p.VisualImage(ctx, "visual:portrait/p-9")
			done <- e
		}()
		select {
		case <-started:
		case e := <-done:
			source.release()
			t.Fatal(name, "ended before its request", e)
		case <-time.After(time.Minute):
			source.release()
			t.Fatal(name, "request never reached")
		}
		change()
		e := waitVisual(t, name, func() error { return <-done })
		source.release()
		if !errors.Is(e, want) {
			t.Fatal(name, e)
		}
	}
	interrupt("deactivation", func() {
		if err := p.setProviderEnabled(ctx, false); err != nil {
			t.Fatal(err)
		}
	}, errProviderDisabled)
	if err = p.setProviderEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	interrupt("consent withdrawal", func() {
		state, err := access.read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = access.apply(ctx, authorization.Patch{Revision: &state.Revision}); err != nil {
			t.Fatal(err)
		}
	}, errProviderAccessDenied)
	grant()
	// An update without the declaration: the workflow stops, and the
	// references are refused afterwards.
	plain := exampleManifest(t, "1.1.0")
	plain.MinCore = "0.0.116"
	next := signExample(t, key, plain)
	interrupt("package change", func() {
		if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", next.Archive, next.Checksum, first.Checksum); w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
	}, errProviderPackageChanged)
	if p.validImage("visual:portrait/p-1") {
		t.Fatal("undeclared workflow reference accepted")
	}
	if _, err = p.Artwork(ctx, "", "visual:portrait/p-1"); err == nil {
		t.Fatal("undeclared workflow run")
	}
}

// Declaration rules of the package format.
func TestVisualDeclaration(t *testing.T) {
	m := withVisuals(t, "1.0.0")
	m.CodeSHA256 = strings.Repeat("0", 64)
	if err := f.ValidateGeneric(m, version); err != nil {
		t.Fatal(err)
	}
	old := m
	old.MinCore = "0.0.115"
	if f.ValidateGeneric(old, version) == nil {
		t.Fatal("workflow accepted below its minimum core")
	}
	undeclared := m
	undeclared.Provider = &f.ProviderDeclaration{}
	*undeclared.Provider = *m.Provider
	undeclared.Provider.Visuals = false
	if f.ValidateGeneric(undeclared, version) == nil {
		t.Fatal("capability without declaration")
	}
	missing := exampleManifest(t, "1.0.0")
	missing.MinCore = "0.0.116"
	missing.Provider.Visuals = true
	if f.ValidateGeneric(missing, version) == nil {
		t.Fatal("declaration without capability")
	}
}
