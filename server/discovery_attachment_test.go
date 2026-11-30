package main

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// A provider declaring its own detail format, for films and music.
type versionedDiscovery struct {
	discoveryFixture
	version int
	details int
	disable bool
	state   providerLifecycle
}

func (p *versionedDiscovery) lifecycle() *providerLifecycle { return &p.state }

func (p *versionedDiscovery) Info() ProviderInfo {
	return ProviderInfo{ID: "versioned", Kinds: []string{"films", "music"}, ContractVersion: 1, DetailVersion: p.version}
}
func (p *versionedDiscovery) Details(_ context.Context, _ string, q MetadataSelection) (Metadata, error) {
	p.details++
	if p.disable {
		// As setProviderEnabled(false): cancel running calls.
		p.state.mu.Lock()
		p.state.disabled = true
		for _, cancel := range p.state.calls {
			cancel(errProviderDisabled)
		}
		p.state.mu.Unlock()
	}
	return Metadata{Title: "Fiche à jour", Provider: "versioned", ProviderID: q.ID, DetailVersion: p.version}, nil
}

// One attachment rule for every kind: an explicit link or the file's own
// identification. Video no longer ignores explicit links, and a same
// identifier in another kind is another work.
func TestDiscoveryAttachmentIsKindNeutral(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	music, films := t.TempDir(), t.TempDir()
	putFile(t, music, "piste.flac", "piste")
	putFile(t, films, "film.mkv", "film")
	for _, l := range []library{{Kind: "music", Path: music}, {Kind: "films", Path: films}} {
		if _, err := c.scan(ctx, l, true); err != nil {
			t.Fatal(err)
		}
	}
	var track, movie media
	for _, m := range getItems(t, c) {
		if m.Kind == "music" {
			track = m
		} else {
			movie = m
		}
	}
	// Music identified by its own metadata designates the work.
	if err := c.saveMetadata(ctx, track, Metadata{Title: "Piste", Album: "Album", Provider: "versioned", ProviderID: "release-1"}); err != nil {
		t.Fatal(err)
	}
	identified, err := c.rememberWork(ctx, "music", Metadata{Title: "Album", Provider: "versioned", ProviderID: "release-1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	// A film explicitly linked to a work, without identification.
	linked, err := c.rememberWork(ctx, "films", Metadata{Title: "Film", Provider: "versioned", ProviderID: "film-1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(`INSERT INTO album_links(media_id,work_id,revision) SELECT id,?,revision FROM media WHERE id=?`, linked, movie.ID); err != nil {
		t.Fatal(err)
	}
	// Same provider identifier in another kind: a different work.
	other, err := c.rememberWork(ctx, "films", Metadata{Title: "Homonyme", Provider: "versioned", ProviderID: "release-1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	items := getItems(t, c)
	for id, want := range map[string]string{identified: track.ID, linked: movie.ID, other: ""} {
		w, err := c.work(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		attachAvailability(&w, items)
		if (want == "" && len(w.LocalIDs) != 0) || (want != "" && (len(w.LocalIDs) != 1 || w.LocalIDs[0] != want)) {
			t.Fatalf("work %s (%s): local files %v, want %q", w.Metadata.Title, w.Kind, w.LocalIDs, want)
		}
	}
}

// Detail refresh follows the provider's declared format, never a list of
// provider names in the host.
func TestDiscoveryDetailRefreshFollowsProviderVersion(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	p := &versionedDiscovery{}
	c.providers = []MetadataProvider{p}
	id, err := c.rememberWork(ctx, "films", Metadata{Title: "Ancienne fiche", Provider: "versioned", ProviderID: "x", DetailVersion: 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := handlerFor(t, c, "video,music")
	open := func() string {
		r := call(t, h, "GET", "/api/v1/discovery/works/"+id, "", nil)
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body.String())
		}
		var detail struct{ Work discoveryWork }
		if err := json.Unmarshal(r.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		return detail.Work.Metadata.Title
	}
	if open() != "Ancienne fiche" || p.details != 0 {
		t.Fatal("refresh without a declared format", p.details)
	}
	p.version = 2
	if open() != "Fiche à jour" || p.details != 1 {
		t.Fatal("declared newer format not refreshed", p.details)
	}
	if open(); p.details != 1 {
		t.Fatal("current format refreshed again", p.details)
	}
	// Provider disabled while fetching a newer format: nothing is stored.
	p.version, p.disable = 3, true
	if r := call(t, h, "GET", "/api/v1/discovery/works/"+id, "", nil); r.Code == 200 {
		t.Fatal("late details accepted", r.Body.String())
	}
	if w, err := c.work(ctx, id); err != nil || w.Metadata.DetailVersion != 2 || w.Metadata.Title != "Fiche à jour" {
		t.Fatal("disabled provider wrote details", w.Metadata, err)
	}
	source, err := os.ReadFile("discovery.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`tmdb|musicbrainz|Kind == "|kind == "`).Match(source) {
		t.Fatal("discovery.go still names providers or media kinds")
	}
}

// The suggestion reason uses the family's own wording for a finished item.
func TestDiscoveryReasonUsesFamilyWording(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	c.providers = []MetadataProvider{&versionedDiscovery{}}
	dir := t.TempDir()
	putFile(t, dir, "piste.flac", "piste")
	if _, err := c.scan(ctx, library{Kind: "music", Path: dir}, true); err != nil {
		t.Fatal(err)
	}
	track := getItems(t, c)[0]
	if err := c.saveMetadata(ctx, track, Metadata{Title: "Piste", Provider: "versioned", ProviderID: "release-1"}); err != nil {
		t.Fatal(err)
	}
	seed, err := c.rememberWork(ctx, "music", Metadata{Title: "Album écouté", Provider: "versioned", ProviderID: "release-1"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(`INSERT INTO user_progress(user_id,media_id,revision,completed) SELECT 'test-user',id,revision,1 FROM media WHERE id=?`, track.ID); err != nil {
		t.Fatal(err)
	}
	h, token := handlerFor(t, c, "video,music")
	r := call(t, h, "POST", "/api/v1/discovery/browse", token, map[string]any{"provider": "versioned", "kind": "music", "seed": seed, "page": 1})
	if r.Code != 200 || !strings.Contains(r.Body.String(), "Parce que vous avez écouté « Album écouté »") {
		t.Fatal(r.Code, r.Body.String())
	}
}

// A manual association wins over the file's identification: the file is
// available on the chosen work only, never also on the identified one.
func TestDiscoveryExplicitAssociationWins(t *testing.T) {
	identified := workID("music", "source", "old")
	chosen := workID("music", "source", "chosen")
	track := media{ID: "track", Kind: "music", WorkID: chosen, Metadata: &Metadata{Provider: "source", ProviderID: "old"}}
	for id, want := range map[string]int{chosen: 1, identified: 0} {
		w := discoveryWork{ID: id, Kind: "music"}
		attachAvailability(&w, []media{track})
		if len(w.LocalIDs) != want {
			t.Fatalf("work %s: local files %v, want %d", id, w.LocalIDs, want)
		}
	}
}
