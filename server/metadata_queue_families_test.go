package main

import (
	"context"
	"os"
	"regexp"
	"testing"
)

// A provider for music, with a host-owned lifecycle that can be disabled
// while a search is running.
type queueMusicFixture struct {
	queueFixture
	state   providerLifecycle
	disable bool
}

func (p *queueMusicFixture) Info() ProviderInfo {
	return ProviderInfo{ID: "queue-music", Name: "Music source", ContractVersion: 1, Kinds: []string{"music", "films"}}
}
func (p *queueMusicFixture) lifecycle() *providerLifecycle { return &p.state }
func (p *queueMusicFixture) Search(ctx context.Context, secret string, q MetadataQuery) ([]MetadataCandidate, error) {
	if p.disable {
		// As setProviderEnabled(false): cancel the running calls.
		p.state.mu.Lock()
		p.state.disabled = true
		for _, cancel := range p.state.calls {
			cancel(errProviderDisabled)
		}
		p.state.mu.Unlock()
	}
	return p.queueFixture.Search(ctx, secret, q)
}

// withQueuedFamilies replaces the family declarations for one test.
func withQueuedFamilies(t *testing.T, families map[string]module) {
	t.Helper()
	saved := availableModules
	availableModules = families
	t.Cleanup(func() { availableModules = saved })
}

// The queue serves the kinds families declare, not a host list: declaring
// music as queued (and films as not) changes what is identified.
func TestMetadataQueueFollowsFamilyDeclarations(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	music, films := t.TempDir(), t.TempDir()
	putFile(t, music, "Chanson.flac", "x")
	putFile(t, films, "Example.2020.mp4", "x")
	for _, l := range []library{{Kind: "music", Path: music}, {Kind: "films", Path: films}} {
		if _, err := c.scan(ctx, l, true); err != nil {
			t.Fatal(err)
		}
	}
	p := &queueMusicFixture{}
	c.providers = []MetadataProvider{p}
	withQueuedFamilies(t, map[string]module{
		"video": {ID: "video", Name: "Films et séries", Kinds: []string{"films", "series"}},
		"music": {ID: "music", Name: "Musique", Kinds: []string{"music"}, Queued: []string{"music"}},
	})
	for range 3 {
		c.metadataStep(ctx, allKinds)
	}
	s := queueState(t, c)
	if len(s.Libraries) != 1 || s.Libraries[0].Matched != 1 || p.searchCount != 1 {
		t.Fatalf("declared music queue: %+v, searches %d", s, p.searchCount)
	}
	for _, m := range getItems(t, c) {
		identified := m.Metadata != nil && m.Metadata.ProviderID != ""
		if identified != (m.Kind == "music") {
			t.Fatalf("%s identified=%v", m.Kind, identified)
		}
	}
	// No family declares a queue: nothing is processed and the routes are gone.
	withQueuedFamilies(t, map[string]module{
		"video": {ID: "video", Name: "Films et séries", Kinds: []string{"films", "series"}},
		"music": {ID: "music", Name: "Musique", Kinds: []string{"music"}},
	})
	c.metadataStep(ctx, allKinds)
	if p.searchCount != 1 {
		t.Fatal("undeclared kind processed")
	}
	h, token := handlerFor(t, c, "video,music")
	if w := call(t, h, "POST", "/api/v1/metadata/queue/resume", token, nil); w.Code != 404 {
		t.Fatal("queue routes without a declared kind", w.Code)
	}
	source, err := os.ReadFile("metadata_queue.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`"(films|series|music)"|'(films|series|music)'|videoKind`).Match(source) {
		t.Fatal("metadata_queue.go still names media kinds")
	}
}

// A provider disabled during an identification leaves the file pending:
// no failure, no metadata, no review state.
func TestMetadataQueueProviderDisabledDuringSearch(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	dir := t.TempDir()
	putFile(t, dir, "Example.2020.mp4", "x")
	if _, err := c.scan(ctx, library{Kind: "films", Path: dir}, true); err != nil {
		t.Fatal(err)
	}
	p := &queueMusicFixture{disable: true}
	c.providers = []MetadataProvider{p}
	c.metadataStep(ctx, allKinds)
	if p.searchCount != 1 {
		t.Fatal("search not started", p.searchCount)
	}
	s := queueState(t, c)
	if s.Libraries[0].Pending != 1 || s.Libraries[0].Failed != 0 || s.Libraries[0].Matched != 0 || s.Libraries[0].Review != 0 {
		t.Fatalf("disabled provider changed the file: %+v", s.Libraries[0])
	}
	if m := getItems(t, c)[0]; m.Metadata != nil && m.Metadata.ProviderID != "" {
		t.Fatal("disabled provider wrote metadata", m.Metadata)
	}
}
