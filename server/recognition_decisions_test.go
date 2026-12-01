package main

import (
	"context"
	"mosaune/extensionkit/modules"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/registry"
	"os"
	"path/filepath"
	"testing"
)

// A series provider fixture: it records searched titles and returns episode
// details carrying their own synopsis, people and genres.
type episodeProvider struct{ searched []string }

func (p *episodeProvider) Info() ProviderInfo {
	return ProviderInfo{ID: "episodes", Name: "Episodes", ContractVersion: 1, Kinds: []string{"series"}}
}
func (p *episodeProvider) Search(_ context.Context, _ string, q MetadataQuery) ([]MetadataCandidate, error) {
	p.searched = append(p.searched, q.Title)
	return []MetadataCandidate{{ID: q.Title, Title: q.Title, Year: q.Year}}, nil
}
func (p *episodeProvider) Details(_ context.Context, _ string, s MetadataSelection) (Metadata, error) {
	return Metadata{Title: "Épisode fourni", Series: "Show officiel", Season: s.Season, Episode: s.Episode, Overview: "Résumé de l’épisode", Cast: []string{"Invité"}, Genres: []string{"Épisode"}, Provider: "episodes", ProviderID: s.ID, MatchState: "matched"}, nil
}
func (p *episodeProvider) Artwork(context.Context, string, string) ([]byte, error) { return nil, nil }

func seriesFiles(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0700); err != nil {
			t.Fatal(err)
		}
		putFile(t, dir, name, name)
	}
	return dir
}

func itemByPath(t *testing.T, c *catalog, rel string) media {
	t.Helper()
	var id string
	if err := c.db.QueryRow(`SELECT id FROM media WHERE relative_path=?`, rel).Scan(&id); err != nil {
		t.Fatal(rel, err)
	}
	for _, m := range getItems(t, c) {
		if m.ID == id {
			return m
		}
	}
	t.Fatal("missing", rel)
	return media{}
}

// legacySeriesModule installs and selects a recognizer that only speaks
// media.recognition.v1, as published before version 2.
func legacySeriesModule(t *testing.T, c *catalog) string {
	t.Helper()
	code, err := os.ReadFile("../extension-kit/capabilities/recognition/v1/testdata/legacy.wasm")
	if err != nil {
		t.Fatal("build the version 1 fixture first (node scripts/project.mjs check)", err)
	}
	m := packageformat.ExecutableManifest{Schema: 2, Name: "Ancien reconnaisseur", Publisher: "Test", MinCore: "0.0.31", Module: protocol.Descriptor{ID: "example.legacy-series", Version: "1.0.0", Capabilities: []string{"media.recognition.v1"}}, Contributions: []packageformat.Contribution{{Role: "media.recognition.v1", Target: "series"}}}
	raw, err := packageformat.CreateExecutable(m, code)
	if err != nil {
		t.Fatal(err)
	}
	p, err := packageformat.ParseExecutable(raw, version)
	if err != nil {
		t.Fatal(err)
	}
	installRecognitionExample(t, c, raw, p)
	recognitionChange(t, c, p.Manifest.Module.ID, "enable")
	recognitionChange(t, c, p.Manifest.Module.ID, "select")
	return p.Manifest.Module.ID
}

// The three Series rules now come from the Series recognition module: the
// queue searches the declared work title, a multi-episode file keeps its local
// record (no manual identification either), a file without series title is
// left to a manual choice, and enrichment keeps these decisions.
func TestSeriesRulesComeFromRecognitionModule(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	dir := seriesFiles(t, "Show/Saison 1/Show S01E02 Titre.mkv", "Show S01E03-E04.mkv", "Bonus.mkv")
	if _, err := c.scan(ctx, library{Kind: "series", Path: dir}, true); err != nil {
		t.Fatal(err)
	}
	episode := itemByPath(t, c, "Show/Saison 1/Show S01E02 Titre.mkv")
	if d := episode.Metadata.Recognition; d == nil || d.Title != "Show" || !d.Part || d.Identification != "automatic" {
		t.Fatalf("episode decision %+v", d)
	}
	p := &episodeProvider{}
	c.providers = []MetadataProvider{p}
	for range 4 {
		c.metadataStep(ctx, allKinds)
	}
	if len(p.searched) != 1 || p.searched[0] != "Show" {
		t.Fatal("searched titles", p.searched)
	}
	episode = itemByPath(t, c, "Show/Saison 1/Show S01E02 Titre.mkv")
	if episode.Metadata.ProviderID != "Show" || episode.Metadata.Title != "Épisode fourni" || episode.Metadata.Recognition == nil || !episode.Metadata.Recognition.Part {
		t.Fatalf("enrichment lost the decision: %+v", episode.Metadata)
	}
	multi, bonus := itemByPath(t, c, "Show S01E03-E04.mkv"), itemByPath(t, c, "Bonus.mkv")
	if multi.Metadata.MatchState != "review" || bonus.Metadata.MatchState != "review" || multi.Metadata.ProviderID != "" || bonus.Metadata.ProviderID != "" {
		t.Fatal("not left for review", multi.Metadata, bonus.Metadata)
	}
	// The work of an episode takes the provider's series title, never the
	// episode's own synopsis, people or genres.
	if _, err := c.localWorks(ctx, allKinds); err != nil {
		t.Fatal(err)
	}
	w, err := c.work(ctx, workID("series", "episodes", "Show"))
	if err != nil || w.Metadata.Title != "Show officiel" || w.Metadata.Overview != "" || len(w.Metadata.Cast) != 0 || len(w.Metadata.Genres) != 0 || w.Metadata.Recognition != nil {
		t.Fatalf("work record %+v %v", w.Metadata, err)
	}
	// "local" refuses a manual identification; "manual" accepts it.
	h, token := handlerFor(t, c, "video,music")
	if r := call(t, h, "PUT", "/api/v1/media/"+multi.ID+"/identify", token, map[string]string{"provider": "episodes", "id": "Show"}); r.Code != 409 {
		t.Fatal("multi-episode identified", r.Code, r.Body.String())
	}
	if r := call(t, h, "PUT", "/api/v1/media/"+bonus.ID+"/identify", token, map[string]string{"provider": "episodes", "id": "Show"}); r.Code != 204 {
		t.Fatal("manual choice refused", r.Code, r.Body.String())
	}
	if m := itemByPath(t, c, "Bonus.mkv"); m.Metadata.ProviderID != "Show" || !m.Metadata.Manual || m.Metadata.Recognition == nil || m.Metadata.Recognition.Identification != "manual" {
		t.Fatalf("manual identification %+v", m.Metadata)
	}
}

// A version 1 module declares nothing: absent fields are not a choice. Its
// files are neither searched nor identified, stay counted apart with an
// explanation and never found a work. Replacing it by a version 2 module and
// rescanning restores the decisions without losing identifications; going
// back to the version 1 module removes them again.
func TestLegacyRecognizerDecisionsAreNotInferred(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	legacy := legacySeriesModule(t, c)
	dir := seriesFiles(t, "Show S01E02.mkv", "Show S01E05.mkv")
	l, err := c.scan(ctx, library{Kind: "series", Path: dir}, true)
	if err != nil {
		t.Fatal(err)
	}
	item := itemByPath(t, c, "Show S01E02.mkv")
	if item.Metadata.Recognition != nil || item.Metadata.Episode != 2 {
		t.Fatalf("legacy decision invented: %+v", item.Metadata)
	}
	p := &episodeProvider{}
	c.providers = []MetadataProvider{p}
	for range 3 {
		c.metadataStep(ctx, allKinds)
	}
	s := queueState(t, c)
	if len(p.searched) != 0 || s.Libraries[0].Undeclared != 2 || s.Libraries[0].Pending != 0 || s.Libraries[0].Failed != 0 || s.State != "rescan" || s.Message == "" {
		t.Fatalf("legacy files processed: searched %v, %+v", p.searched, s)
	}
	h, token := handlerFor(t, c, "video,music")
	if r := call(t, h, "PUT", "/api/v1/media/"+item.ID+"/identify", token, map[string]string{"provider": "episodes", "id": "Show"}); r.Code != 409 {
		t.Fatal("undeclared file identified", r.Code)
	}
	// An earlier identification (kept from before) does not found a work.
	if err = c.saveMetadata(ctx, item, Metadata{Title: "Épisode", Series: "Show officiel", Season: 1, Episode: 2, Overview: "Résumé", Provider: "episodes", ProviderID: "Show", MatchState: "matched", Manual: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(`UPDATE media SET position=42 WHERE id=?`, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = c.localWorks(ctx, allKinds); err != nil {
		t.Fatal(err)
	}
	var works int
	if err = c.db.QueryRow(`SELECT COUNT(*) FROM works`).Scan(&works); err != nil || works != 0 {
		t.Fatal("undeclared file founded a work", works, err)
	}
	// Replacement by the supplied version 2 module, then a new analysis.
	recognitionChange(t, c, "series", "select")
	if _, err = c.scan(ctx, l, false); err != nil {
		t.Fatal(err)
	}
	item = itemByPath(t, c, "Show S01E02.mkv")
	var position int
	if err = c.db.QueryRow(`SELECT position FROM media WHERE id=?`, item.ID).Scan(&position); err != nil || position != 42 {
		t.Fatal("progress lost", position, err)
	}
	if d := item.Metadata.Recognition; d == nil || d.Title != "Show" || !d.Part || item.Metadata.ProviderID != "Show" || !item.Metadata.Manual || item.Metadata.Title != "Épisode" {
		t.Fatalf("rescan lost the identification or the decision: %+v %+v", item.Metadata, d)
	}
	if _, err = c.localWorks(ctx, allKinds); err != nil {
		t.Fatal(err)
	}
	if w, e := c.work(ctx, workID("series", "episodes", "Show")); e != nil || w.Metadata.Title != "Show officiel" || w.Metadata.Overview != "" {
		t.Fatalf("work %+v %v", w.Metadata, e)
	}
	// Back to the version 1 module: its decisions are removed, not kept from
	// the previous module; the identification stays.
	recognitionChange(t, c, legacy, "select")
	if _, err = c.scan(ctx, l, false); err != nil {
		t.Fatal(err)
	}
	if item = itemByPath(t, c, "Show S01E02.mkv"); item.Metadata.Recognition != nil || item.Metadata.ProviderID != "Show" {
		t.Fatalf("legacy rescan: %+v", item.Metadata)
	}
}

// A write based on a decision that changed meanwhile (new analysis, another
// module) is refused as a whole.
func TestStaleRecognitionDecisionRefused(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	dir := seriesFiles(t, "Show S01E02.mkv")
	if _, err := c.scan(ctx, library{Kind: "series", Path: dir}, true); err != nil {
		t.Fatal(err)
	}
	read := itemByPath(t, c, "Show S01E02.mkv")
	if _, err := c.db.Exec(`UPDATE metadata SET data=json_set(data,'$.recognition',json('{"identification":"local"}')) WHERE media_id=?`, read.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.saveMetadata(ctx, read, Metadata{Title: "Fourni", Provider: "episodes", ProviderID: "Show", MatchState: "matched"}); err == nil {
		t.Fatal("stale decision accepted")
	}
	if m := itemByPath(t, c, "Show S01E02.mkv"); m.Metadata.ProviderID != "" || m.Metadata.Recognition.Identification != "local" {
		t.Fatalf("partial write: %+v", m.Metadata)
	}
}

// Schema 53 updates only an intact factory recognizer at 0.1.0 and keeps its
// state; a removed one is not recreated. Stored records then receive their
// decisions by name, without touching identification, choices or progress. A
// module disabled during that completion writes nothing.
func TestRecognitionDecisionsMigrationAndCompletion(t *testing.T) {
	c, dir := testCatalog(t)
	ctx := testContext(context.Background())
	legacyCode, err := os.ReadFile("../extension-kit/capabilities/recognition/v1/testdata/legacy.wasm")
	if err != nil {
		t.Fatal("build the version 1 fixture first (node scripts/project.mjs check)", err)
	}
	// Simulate a 0.1.0 factory Series recognizer (version 1 contract).
	store := registry.SQLStore{DB: c.db}
	s, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := modules.Descriptor("series")
	old.Version = "0.1.0"
	old.Capabilities = []string{"media.recognition.v1"}
	entry := registry.Entry{Descriptor: old, CodeSHA256: recognitionHash(legacyCode)}
	if _, err = store.Commit(ctx, s.Revision, registry.Change{Operation: "restore", ID: old.ID, Entry: &entry}); err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(`UPDATE recognition_packages SET code=? WHERE id=?`, legacyCode, old.ID); err != nil {
		t.Fatal(err)
	}
	recognitionChange(t, c, "films", "remove")
	files := seriesFiles(t, "Show S01E02.mkv", "Show S01E03.mkv")
	if _, err = c.scan(ctx, library{Kind: "series", Path: files}, true); err != nil {
		t.Fatal(err)
	}
	kept := itemByPath(t, c, "Show S01E02.mkv")
	if kept.Metadata.Recognition != nil {
		t.Fatal("old module declared a decision")
	}
	if err = c.saveMetadata(ctx, kept, Metadata{Title: "Épisode", Series: "Show", Episode: 2, Provider: "episodes", ProviderID: "Show", MatchState: "matched", Manual: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(`UPDATE media SET position=42 WHERE id=?; PRAGMA user_version=52`, kept.ID); err != nil {
		t.Fatal(err)
	}
	c.close()
	next, err := openCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer next.close()
	s, err = (registry.SQLStore{DB: next.db}).Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, code, _ := modules.Lookup("series")
	updated, ok := registryEntryFor(s, old.ID)
	if !ok || updated.Descriptor.Version != "0.2.0" || updated.Descriptor.Capabilities[0] != "media.recognition.v2" || !updated.Enabled || updated.CodeSHA256 != recognitionHash(code) {
		t.Fatalf("factory not updated: %+v", updated)
	}
	films, _ := modules.Descriptor("films")
	if _, present := registryEntryFor(s, films.ID); present {
		t.Fatal("removed factory recognizer recreated")
	}
	var v int
	if err = next.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != catalogSchemaVersion {
		t.Fatal(v, err)
	}
	// Disabled while completing: nothing written.
	recognitionDecisionsHook = func() { recognitionChange(t, next, "series", "disable") }
	err = next.completeKindDecisions(ctx, "series")
	recognitionDecisionsHook = nil
	if err == nil || itemByPath(t, next, "Show S01E03.mkv").Metadata.Recognition != nil {
		t.Fatal("disabled module wrote decisions", err)
	}
	recognitionChange(t, next, "series", "enable")
	if err = next.completeKindDecisions(ctx, "series"); err != nil {
		t.Fatal(err)
	}
	m := itemByPath(t, next, "Show S01E02.mkv")
	var position int
	if err = next.db.QueryRow(`SELECT position FROM media WHERE id=?`, m.ID).Scan(&position); err != nil || position != 42 {
		t.Fatal("progress changed", position, err)
	}
	if d := m.Metadata.Recognition; d == nil || d.Title != "Show" || !d.Part || m.Metadata.ProviderID != "Show" || !m.Metadata.Manual || m.Metadata.Title != "Épisode" {
		t.Fatalf("completion: %+v %+v", m.Metadata, d)
	}
	if other := itemByPath(t, next, "Show S01E03.mkv"); other.Metadata.Recognition == nil {
		t.Fatal("undecided record left")
	}
}
