package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mosaune/extensionkit/authorization"
	runtime "mosaune/extensionkit/runtime"
)

// #29: starting a provider engine waits for a budget slot only as long as the
// request, keeps the cause of a cancellation, reports a full budget as
// temporary (503, Retry-After, "Réessayez") instead of a package defect, and
// the same search succeeds as soon as a slot is given back.
func TestProviderStartFollowsTheRequestAndTheBudget(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "Clé de test", Key: pub}} }
	h, token := handlerFor(t, c, "video")
	first := exampleArchive(t, key, "1.0.0")
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", first.Archive, first.Checksum, ""); w.Code != 201 {
		t.Fatal("install", w.Code, w.Body.String())
	}
	p := c.provider("exemple").(*genericProvider)
	source := &fictionalSource{token: "jeton-fictif-42"}
	p.client.Transport = source
	if w := call(t, h, "PUT", "/api/v1/metadata/providers/exemple/state", token, map[string]bool{"enabled": true}); w.Code != 200 {
		t.Fatal("enable", w.Code, w.Body.String())
	}
	access := "/api/v1/extensions/" + exampleModule + "/authorizations"
	var state authorization.State
	if w := call(t, h, "GET", access, token, nil); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil {
		t.Fatal("access state", w.Code, w.Body.String())
	}
	if w := call(t, h, "PUT", access, token, map[string]any{"revision": state.Revision, "granted": state.Requested, "sources": declaredSources(t, h, access, token)}); w.Code != 204 {
		t.Fatal("grant", w.Code, w.Body.String())
	}
	if w := call(t, h, "PUT", "/api/v1/extensions/"+exampleModule+"/configuration", token, map[string]any{"values": map[string]string{"jeton": source.token}}); w.Code != 204 {
		t.Fatal("settings", w.Code, w.Body.String())
	}
	media := t.TempDir()
	putFile(t, media, "Lumiere.d.hiver.2011.mp4", "data")
	if _, err := c.scan(testContext(ctx), library{Path: media, Kind: "films"}, true); err != nil {
		t.Fatal(err)
	}
	item := getItems(t, c)[0]
	search := func() *httptest.ResponseRecorder {
		return call(t, h, "POST", "/api/v1/media/"+item.ID+"/search-metadata", token, map[string]string{"provider": "exemple", "query": "Lumière"})
	}
	if w := search(); w.Code != 200 {
		t.Fatal("search before saturation", w.Code, w.Body.String())
	}
	// Drop the running engine: the next search has to start one.
	p.mu.Lock()
	running := p.engine
	p.engine = nil
	p.mu.Unlock()
	_ = running.Close()

	// A server budget with a single engine slot, taken by another extension.
	saved := extensionBudget
	t.Cleanup(func() { extensionBudget = saved })
	extensionBudget = mustExtensionBudget(runtime.BudgetLimits{Engines: 1, Jobs: 4, MemoryMiB: 1024, ModuleJobs: 4, Wait: 500 * time.Millisecond})
	other, err := runtime.New(ctx, extensionLimits())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })

	// The request ends first: its cause is kept, without waiting for the budget.
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := p.Search(short, "", MetadataQuery{Kind: "films", Title: "Lumière"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("request deadline replaced", err)
	}
	if waited := time.Since(start); waited > 300*time.Millisecond {
		t.Fatal("start kept waiting after the request ended", waited)
	}
	// The budget stays full: temporary, retry later, the package is not blamed.
	w := search()
	if w.Code != 503 || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "Réessayez") || strings.Contains(w.Body.String(), "restaurez") {
		t.Fatal("saturation not reported as temporary", w.Code, w.Header(), w.Body.String())
	}
	if got := extensionBudget.Usage(); got.Engines != 1 || got.Jobs != 0 {
		t.Fatalf("refused start kept a reservation: %+v", got)
	}
	// A slot is given back: the same search succeeds at once.
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if w = search(); w.Code != 200 {
		t.Fatal("search after a slot was freed", w.Code, w.Body.String())
	}
	p.mu.Lock()
	started := p.engine
	p.mu.Unlock()
	if started == nil {
		t.Fatal("engine not kept after the request")
	}
	if w = search(); w.Code != 200 {
		t.Fatal("started engine ended with its request", w.Code, w.Body.String())
	}
}

// A real start defect keeps the package diagnostic; only the budget and the
// request's own end change the message.
func TestExtensionFailureKeepsTheCause(t *testing.T) {
	defect := errors.New("défaut du paquet")
	if err := extensionFailure(context.Background(), errors.New("compile"), defect); err != defect {
		t.Fatal("defect", err)
	}
	if err := extensionFailure(context.Background(), runtime.ErrBudget, defect); err != errExtensionsBusy {
		t.Fatal("budget", err)
	}
	ended, cancel := context.WithCancelCause(context.Background())
	cancel(errProviderModuleUnavailable)
	if err := extensionFailure(ended, runtime.ErrBudget, defect); err != errProviderModuleUnavailable {
		t.Fatal("cause", err)
	}
	w := httptest.NewRecorder()
	providerProblem(w, defect)
	if w.Code != 502 || w.Header().Get("Retry-After") != "" {
		t.Fatal("defect answer", w.Code)
	}
}
