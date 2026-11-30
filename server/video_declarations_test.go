package main

import (
	"context"
	"os"
	"regexp"
	"testing"
)

// videoKind is a test-only "allowed" filter (films and series enabled) used
// by the acquisition tests; the server itself no longer has it.
func videoKind(kind string) bool { return kind == "films" || kind == "series" }

// Poster choice follows the family declaration (module.Posters): a family
// declaring films only refuses series, and music can be offered by declaring it.
func TestPosterChoiceFollowsFamilyDeclarations(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	films, _ := c.rememberWork(ctx, "films", Metadata{Title: "Film", Provider: "fixture", ProviderID: "f"}, false)
	series, _ := c.rememberWork(ctx, "series", Metadata{Title: "Série", Provider: "fixture", ProviderID: "s"}, false)
	album, _ := c.rememberWork(ctx, "music", Metadata{Title: "Album", Provider: "fixture", ProviderID: "a"}, false)
	accepts := func(id string) bool {
		_, err := c.posterTarget(ctx, "works", id)
		return err == nil
	}
	if !accepts(films) || !accepts(series) || accepts(album) {
		t.Fatal("current declarations")
	}
	withQueuedFamilies(t, map[string]module{
		"video": {ID: "video", Name: "Films et séries", Kinds: []string{"films", "series"}, Posters: []string{"films"}},
		"music": {ID: "music", Name: "Musique", Kinds: []string{"music"}, Posters: []string{"music"}},
	})
	if !accepts(films) || accepts(series) || !accepts(album) {
		t.Fatal("replacement declarations ignored")
	}
}

// Neither acquisition nor posters name video kinds any more: acquisition asks
// the connector list, its season rule stays in the acquisition component.
func TestAcquisitionAndPostersNameNoVideoKind(t *testing.T) {
	for _, file := range []string{"acquisition.go", "posters.go"} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`videoKind|allowed\("(films|series)"\)|Kind == "films"`).Match(source) {
			t.Fatal(file, "still names video kinds")
		}
	}
	// The Series rules now come from the recognition module (0.0.101): the
	// queue, identification and work records name no media kind.
	for _, file := range []string{"recognition_decisions.go", "metadata_queue.go", "metadata_http.go", "discovery.go"} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`"(films|series|music)"|seriesWorkMetadata|seriesQueueTitle`).Match(source) {
			t.Fatal(file, "still names a media kind")
		}
	}
	if _, err := os.Stat("family_rules.go"); err == nil {
		t.Fatal("family_rules.go is back")
	}
}

// The season rule (films take none) is the acquisition component's: the
// host no longer names kinds, and a film with a season is still refused.
func TestAcquisitionFilmSeasonRefusedByComponent(t *testing.T) {
	_, h, token, _, work, f := setupAcquisition(t, "films")
	before := len(f.writes)
	r := call(t, h, "POST", "/api/v1/acquisition/preview", token, requestInput{WorkID: work, Season: 1})
	if r.Code == 200 || len(f.writes) != before {
		t.Fatal("film with a season accepted", r.Code, r.Body.String())
	}
}
