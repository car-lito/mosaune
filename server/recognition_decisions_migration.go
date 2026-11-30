package main

import (
	"context"
	"database/sql"
	"mosaune/extensionkit/modules"
	"mosaune/extensionkit/registry"
)

// Schema 53: the factory recognizers move to media.recognition.v2 (0.2.0),
// which declares work decisions. Only an installed factory copy at exactly
// 0.1.0 with intact stored bytes is updated; its enabled state is kept.
// Removed packages, imported versions and explicit alternative selections are
// never replaced or recreated. Stored records gain their decisions later, by
// name only (completeRecognitionDecisions or the next scan).
func migrateRecognitionDecisions(db *sql.DB) error {
	var v int
	if e := db.QueryRow("PRAGMA user_version").Scan(&v); e != nil {
		return e
	}
	if v >= 53 {
		return nil
	}
	ctx := context.Background()
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	store := registry.SQLStore{DB: tx}
	for _, kind := range recognitionKinds {
		desc, next, e := modules.Lookup(kind)
		if e != nil {
			return e
		}
		s, e := store.Load(ctx)
		if e != nil {
			return e
		}
		entry, present := registryEntryFor(s, desc.ID)
		if !present || entry.Descriptor.Version != "0.1.0" {
			continue
		}
		var code, manifest, archive []byte
		e = tx.QueryRowContext(ctx, "SELECT code,manifest,archive FROM recognition_packages WHERE id=? AND kind=?", desc.ID, kind).Scan(&code, &manifest, &archive)
		if e == sql.ErrNoRows {
			continue
		}
		if e != nil {
			return e
		}
		if len(manifest) != 0 || len(archive) != 0 || recognitionHash(code) != entry.CodeSHA256 {
			continue
		}
		updated := registry.Entry{Descriptor: desc, CodeSHA256: recognitionHash(next)}
		if _, e = store.Commit(ctx, s.Revision, registry.Change{Operation: "update", ID: desc.ID, Entry: &updated}); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE recognition_packages SET code=? WHERE id=?", next, desc.ID); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "PRAGMA user_version=53"); e != nil {
		return e
	}
	return tx.Commit()
}
