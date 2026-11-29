package main

import (
	"context"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/configuration"
	"testing"
)

// A provider other than TMDB keeps its settings across package versions:
// a field a version stops declaring stays stored but hidden and not writable,
// it returns with a version (or rollback) that declares it, a retyping of a
// stored field is refused without erasure, and other owners are untouched.
func TestProviderSettingsSurviveVersionsForAnotherOwner(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	store := configuration.SQLStore{DB: c.db}
	const owner = "fixture.other-source"
	token := configuration.Field{ID: "token", Label: "Clé", Type: "secret", MinLength: 8, MaxLength: 64, Format: "token"}
	region := configuration.Field{ID: "region", Label: "Région", Type: "select", Options: []configuration.Option{{Value: "be", Label: "Belgique"}, {Value: "fr", Label: "France"}}}
	v1 := configuration.Schema{Version: 1, Title: "Autre source", Fields: []configuration.Field{token, region}}
	v2 := configuration.Schema{Version: 1, Title: "Autre source", Fields: []configuration.Field{token, {ID: "language", Label: "Langue", Type: "text", MaxLength: 10}}}
	// v1, v2 and v3 are the settings of three package versions (schema format 1).
	raw := func(v string) json.RawMessage { b, _ := json.Marshal(v); return b }

	// Another owner must not be affected by these transitions.
	const neighbour = "fixture.neighbour"
	if err := registerProviderSettingsFor(ctx, store, neighbour, configuration.Schema{Version: 1, Title: "Voisin", Fields: []configuration.Field{{ID: "note", Label: "Note", Type: "text", MaxLength: 20}}}); err != nil {
		t.Fatal(err)
	}
	other, _ := store.For(neighbour)
	if err := other.Apply(ctx, configuration.Patch{Values: map[string]json.RawMessage{"note": raw("garder")}}); err != nil {
		t.Fatal(err)
	}
	neighbourBefore, _ := other.Read(ctx)

	if err := registerProviderSettingsFor(ctx, store, owner, v1); err != nil {
		t.Fatal(err)
	}
	bound, _ := store.For(owner)
	if err := bound.Apply(ctx, configuration.Patch{Values: map[string]json.RawMessage{"token": raw("secret-123"), "region": raw("fr")}}); err != nil {
		t.Fatal(err)
	}
	before, _ := bound.Read(ctx)

	// Update: region is no longer declared, language is new.
	if err := registerProviderSettingsFor(ctx, store, owner, v2); err != nil {
		t.Fatal(err)
	}
	after, _ := bound.Read(ctx)
	if string(after.Values["region"]) != `"fr"` || !after.SecretsConfigured["token"] {
		t.Fatal("update lost settings", after.Values, after.SecretsConfigured)
	}
	if after.Revision <= before.Revision {
		t.Fatal("old forms not invalidated by the update")
	}
	if shown := projectProviderSettings(after, v2); shown.Values["region"] != nil || !shown.SecretsConfigured["token"] {
		t.Fatal("dormant field exposed or key hidden", shown.Values, shown.SecretsConfigured)
	}
	if _, err := v2.NormalizePatch(configuration.Patch{Values: map[string]json.RawMessage{"region": raw("be")}}); err == nil {
		t.Fatal("dormant field writable through the new form")
	}
	patch, err := v2.NormalizePatch(configuration.Patch{Values: map[string]json.RawMessage{"language": raw("nl")}})
	if err != nil {
		t.Fatal(err)
	}
	if err = bound.Apply(ctx, patch); err != nil {
		t.Fatal(err)
	}

	// A version retyping a stored field is refused; nothing is erased.
	v3 := configuration.Schema{Version: 1, Title: "Autre source", Fields: []configuration.Field{token, {ID: "region", Label: "Région", Type: "text", MaxLength: 10}}}
	if err = registerProviderSettingsFor(ctx, store, owner, v3); !errors.Is(err, configuration.ErrIncompatible) {
		t.Fatal("retyped field accepted", err)
	}
	kept, _ := bound.Read(ctx)
	if string(kept.Values["region"]) != `"fr"` || string(kept.Values["language"]) != `"nl"` {
		t.Fatal("refused update changed settings", kept.Values)
	}

	// Rollback to v1: region is visible again, language becomes dormant.
	if err = registerProviderSettingsFor(ctx, store, owner, v1); err != nil {
		t.Fatal(err)
	}
	back, _ := bound.Read(ctx)
	shown := projectProviderSettings(back, v1)
	if string(shown.Values["region"]) != `"fr"` || shown.Values["language"] != nil || string(back.Values["language"]) != `"nl"` {
		t.Fatal("rollback did not restore declared fields", back.Values)
	}
	if secret, err := bound.Secret(ctx, "token"); err != nil || secret != "secret-123" {
		t.Fatal("key lost across versions")
	}
	if neighbourAfter, _ := other.Read(ctx); neighbourAfter.Revision != neighbourBefore.Revision || string(neighbourAfter.Values["note"]) != `"garder"` {
		t.Fatal("another owner changed", neighbourAfter.Values)
	}
}
