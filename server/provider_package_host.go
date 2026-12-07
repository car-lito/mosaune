package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/configuration"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/registry"
	runtime "mosaune/extensionkit/runtime"
)

// trustedKey is a signing key the administrator's installation accepts. By
// default only the official key is trusted (owner decision, E3): adding a
// repository never adds a key.
type trustedKey struct {
	Label string
	Key   ed25519.PublicKey
}

var errProviderPackageChanged = errors.New("L’installation a changé. Vérifiez de nouveau le paquet.")

func officialProviderKeys() []trustedKey {
	return []trustedKey{{Label: "Clé officielle Mosaune", Key: trustedProviderKey()}}
}

// providerPackageHost is the generic part of provider package management:
// one stored package (and its previous version) per provider, signature
// checks against the trusted keys, registry, declared settings and service
// authorizations, all in the caller's transaction. It names no provider. An
// adapter supplies its identity, its manifest profile (Validator) and loads
// or unloads its own engine around these operations.
type providerPackageHost struct {
	db       *sql.DB
	provider string
	validate packageformat.Validator
	keys     func() []trustedKey
	// guard, when set, checks the slot's own preconditions inside the write
	// transaction, after the expected state, and may only narrow activation
	// (enabled in, enabled out). A failure writes nothing.
	guard func(ctx context.Context, tx *sql.Tx, enabled bool) (bool, error)
	// migrate, when set, converts the slot's stored data for the candidate
	// in the same write transaction: it commits with the package or not at all.
	migrate func(ctx context.Context, tx *sql.Tx) error
}

func (h providerPackageHost) trusted() []ed25519.PublicKey {
	keys := []ed25519.PublicKey{}
	for _, k := range h.keys() {
		keys = append(keys, k.Key)
	}
	return keys
}

// parse authenticates and validates an archive; signer is the trusted key's label.
func (h providerPackageHost) parse(raw []byte) (packageformat.Package, string, error) {
	keys := h.keys()
	pack, i, err := packageformat.ParseSigned(raw, h.trusted(), version, h.validate)
	if err != nil {
		return pack, "", err
	}
	return pack, keys[i].Label, nil
}

func (h providerPackageHost) installed(ctx context.Context) (packageformat.Package, error) {
	if h.db == nil {
		return packageformat.Package{}, sql.ErrNoRows
	}
	var raw []byte
	if err := h.db.QueryRowContext(ctx, `SELECT archive FROM provider_packages WHERE id=?`, h.provider).Scan(&raw); err != nil {
		return packageformat.Package{}, err
	}
	pack, _, err := h.parse(raw)
	return pack, err
}

// registered returns the registry entry that must match the installed bytes.
func (h providerPackageHost) registered(ctx context.Context, pack packageformat.Package) (registry.Entry, int64, error) {
	s, err := (registry.SQLStore{DB: h.db}).Load(ctx)
	if err != nil {
		return registry.Entry{}, 0, err
	}
	entry, ok := registryEntryFor(s, pack.Manifest.Descriptor.ID)
	a, _ := json.Marshal(entry.Descriptor)
	b, _ := json.Marshal(pack.Manifest.Descriptor)
	if !ok || entry.CodeSHA256 != pack.Manifest.CodeSHA256 || string(a) != string(b) {
		return registry.Entry{}, s.Revision, errors.New("Enregistrement de l’extension absent ou incohérent. Réinstallez une version vérifiée du paquet.")
	}
	return entry, s.Revision, nil
}

func (h providerPackageHost) state(ctx context.Context, runtime map[string]bool) (providerPackageState, error) {
	state := providerPackageState{Runtime: runtime}
	current, err := h.installed(ctx)
	if err == sql.ErrNoRows {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	state.Package = &current
	entry, revision, registeredErr := h.registered(ctx, current)
	if registeredErr != nil {
		state.RegistrationWarning = "L’enregistrement de ce paquet doit être réparé avant son démarrage. Installez une version vérifiée plus récente."
	} else {
		deps := append([]string{}, entry.Descriptor.Dependencies...)
		state.Registration = &providerRegistration{Revision: revision, Wanted: entry.Enabled, Dependencies: deps, Choices: entry.Choices}
	}
	var raw []byte
	if err = h.db.QueryRowContext(ctx, `SELECT previous,previous_checksum FROM provider_packages WHERE id=?`, h.provider).Scan(&raw, &state.PreviousChecksum); err != nil {
		return state, err
	}
	if len(raw) > 0 {
		previous, _, e := h.parse(raw)
		if e != nil {
			return state, e
		}
		state.PreviousVersion = previous.Manifest.Descriptor.Version
	}
	return state, nil
}

// checkMutation verifies, before any engine is prepared, that the stored
// package is still the expected one and that the candidate may replace it.
func (h providerPackageHost) checkMutation(ctx context.Context, pack packageformat.Package, expected string, rollback bool) (packageformat.Package, bool, error) {
	current, err := h.installed(ctx)
	exists := err == nil
	if err != nil && err != sql.ErrNoRows {
		return current, false, err
	}
	if current.Checksum != expected {
		return current, exists, errProviderPackageChanged
	}
	if exists && current.Manifest.Descriptor.ID != pack.Manifest.Descriptor.ID {
		return current, exists, errors.New("Une mise à jour doit conserver l’identifiant du module installé.")
	}
	if exists && !rollback && packageformat.Compare(pack.Manifest.Descriptor.Version, current.Manifest.Descriptor.Version) <= 0 {
		return current, exists, errors.New("La mise à jour doit avoir une version supérieure.")
	}
	if rollback {
		var checksum string
		if err = h.db.QueryRowContext(ctx, `SELECT previous_checksum FROM provider_packages WHERE id=?`, h.provider).Scan(&checksum); err != nil || checksum != pack.Checksum {
			return current, exists, errors.New("Version précédente modifiée ou absente.")
		}
	}
	return current, exists, nil
}

// previousPackage returns the stored previous version for a restoration.
func (h providerPackageHost) previousPackage(ctx context.Context, previous string) (packageformat.Package, error) {
	var raw []byte
	var checksum string
	if err := h.db.QueryRowContext(ctx, `SELECT previous,previous_checksum FROM provider_packages WHERE id=?`, h.provider).Scan(&raw, &checksum); err != nil || len(raw) == 0 || checksum != previous {
		return packageformat.Package{}, errors.New("Version précédente absente ou modifiée.")
	}
	pack, _, err := h.parse(raw)
	if err != nil {
		return pack, errProviderRollbackCorrupt
	}
	return pack, nil
}

// commit replaces the stored package (keeping the replaced one as previous)
// and records registry state, declared settings and service declarations in
// the caller's transaction. Authorizations keep earlier denials and are never
// granted by an update.
func (h providerPackageHost) commit(ctx context.Context, tx *sql.Tx, pack, current packageformat.Package, enabled, rollback bool) error {
	// The expected state was checked before preparing the candidate; another
	// installation, restoration or removal may have committed since. Recheck it
	// here, in the write transaction, before any package, registry or settings
	// change (the catalogue database has a single connection).
	var stored, previous string
	err := tx.QueryRowContext(ctx, `SELECT checksum,previous_checksum FROM provider_packages WHERE id=?`, h.provider).Scan(&stored, &previous)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if stored != current.Checksum { // empty on both sides when nothing is installed
		return errProviderPackageChanged
	}
	if rollback && previous != pack.Checksum {
		return errors.New("Version précédente modifiée ou absente.")
	}
	// The module identity belongs to one provider for good: its registry entry,
	// settings, keys and consents must never be taken by another package.
	if err = h.claimModule(ctx, tx, pack.Manifest.Descriptor.ID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO provider_packages(id,archive,checksum,previous,previous_checksum) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET archive=excluded.archive,checksum=excluded.checksum,previous=excluded.previous,previous_checksum=excluded.previous_checksum`, h.provider, pack.Archive, pack.Checksum, current.Archive, current.Checksum)
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO provider_runtime(id,enabled) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled`, h.provider, enabled)
	}
	if err == nil {
		err = registerProviderPackage(ctx, tx, pack, enabled, rollback)
	}
	if err == nil {
		// Settings belong to the installed module, never to another provider.
		err = registerProviderSettingsFor(ctx, configuration.SQLStore{DB: tx}, pack.Manifest.Descriptor.ID, pack.Manifest.Settings)
	}
	if err == nil {
		err = (authorization.SQLStore{DB: tx}).Register(ctx, pack.Manifest.Descriptor)
	}
	// A consent covers the destinations of the package it was given for. A
	// consent kept after a removal (with the module's settings) never covers a
	// reinstallation: nothing is installed to compare with, so the new package
	// starts without network access. On the generic adapter, consent is per
	// source (E3 lot 3): an update keeps the module switch and the consents of
	// unchanged sources, and new or changed sources wait for the
	// administrator. Another adapter keeps the former rule: any new or changed
	// destination withdraws the whole grant.
	fresh := current.Checksum == ""
	owner := pack.Manifest.Descriptor.ID
	if err == nil && (fresh || !servedByGeneric(pack.Manifest) && networkWidened(current.Manifest, pack.Manifest)) {
		err = revokeServiceAccess(ctx, tx, owner)
	}
	if err == nil {
		err = reconcileSourceConsents(ctx, tx, owner, current.Manifest, pack.Manifest, fresh)
	}
	return err
}

var errModuleTaken = errors.New("Ce module appartient à un autre fournisseur ou composant de Mosaune. Le paquet est refusé.")

// claimModule binds the module to this provider, or refuses when the
// identity belongs to another provider or to any other registered module.
func (h providerPackageHost) claimModule(ctx context.Context, tx *sql.Tx, module string) error {
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT provider FROM provider_modules WHERE module=?`, module).Scan(&owner)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil {
		if owner != h.provider {
			return errModuleTaken
		}
		return nil
	}
	// Unbound: no registry entry may already use this identity.
	s, err := (registry.SQLStore{DB: tx}).Load(ctx)
	if err != nil {
		return err
	}
	if _, ok := registryEntryFor(s, module); ok {
		return errModuleTaken
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO provider_modules(module,provider) VALUES(?,?)`, module, h.provider)
	return err
}

// networkWidened reports a destination the previous package did not declare:
// a new base address, or a redirect origin not declared before for that same
// source, or a redirect domain not declared before for that source (a
// destination moved to another source is a change too).
func networkWidened(old, next packageformat.Manifest) bool {
	if next.Transport == nil {
		return false
	}
	known := map[string]bool{}
	if old.Transport != nil {
		for _, s := range old.Transport.Sources {
			known[s.BaseURL] = true
			for _, r := range s.Redirects {
				known[s.ID+"\x00"+r] = true
			}
			for _, d := range s.RedirectDomains {
				known[s.ID+"\x00*."+d] = true
			}
		}
	}
	for _, s := range next.Transport.Sources {
		if !known[s.BaseURL] {
			return true
		}
		for _, r := range s.Redirects {
			if !known[s.ID+"\x00"+r] {
				return true
			}
		}
		// Subdomains of a name are a wider scope than its exact origin.
		for _, d := range s.RedirectDomains {
			if !known[s.ID+"\x00*."+d] {
				return true
			}
		}
	}
	return false
}

func revokeServiceAccess(ctx context.Context, tx *sql.Tx, owner string) error {
	store := authorization.SQLStore{DB: tx}
	state, err := store.Read(ctx, owner)
	if err != nil {
		return err
	}
	if len(state.Granted) == 0 {
		return nil
	}
	return store.Apply(ctx, owner, authorization.Patch{Revision: &state.Revision})
}

// archiveManifest reads the manifest of a stored archive (already
// authenticated when it was installed), for migrations only.
func archiveManifest(raw []byte) (packageformat.Manifest, bool) {
	var m packageformat.Manifest
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return m, false
	}
	for _, f := range z.File {
		if f.Name != "extension.json" || f.UncompressedSize64 > 64<<10 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return m, false
		}
		err = json.NewDecoder(io.LimitReader(r, 64<<10)).Decode(&m)
		r.Close()
		return m, err == nil
	}
	return m, false
}

// archiveModuleID reads the module identity of a stored archive (already
// authenticated when it was installed).
func archiveModuleID(raw []byte) string {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return ""
	}
	for _, f := range z.File {
		if f.Name != "extension.json" || f.UncompressedSize64 > 64<<10 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return ""
		}
		var m struct {
			Module struct {
				ID string `json:"id"`
			} `json:"module"`
		}
		err = json.NewDecoder(io.LimitReader(r, 64<<10)).Decode(&m)
		r.Close()
		if err == nil {
			return m.Module.ID
		}
	}
	return ""
}

// Schema 54: provider_modules records which provider owns each provider
// module identity. Kept after removal, like the module's settings and
// consents. Existing packages (current and previous) are bound to their
// provider; TMDB's module is bound even when its package was removed.
func migrateProviderModules(db *sql.DB) error {
	var v int
	if e := db.QueryRow("PRAGMA user_version").Scan(&v); e != nil {
		return e
	}
	if v >= 54 {
		return nil
	}
	ctx := context.Background()
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS provider_modules(module TEXT PRIMARY KEY,provider TEXT NOT NULL)`); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_modules(module,provider) VALUES(?, 'tmdb')`, tmdbConfigurationOwner); e != nil {
		return e
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,archive,COALESCE(previous,x'') FROM provider_packages ORDER BY id`)
	if e != nil {
		return e
	}
	type binding struct{ module, provider string }
	bindings := []binding{}
	for rows.Next() {
		var id string
		var archive, previous []byte
		if e = rows.Scan(&id, &archive, &previous); e != nil {
			rows.Close()
			return e
		}
		for _, raw := range [][]byte{archive, previous} {
			if module := archiveModuleID(raw); module != "" {
				bindings = append(bindings, binding{module, id})
			}
		}
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, b := range bindings {
		if _, e = tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_modules(module,provider) VALUES(?,?)`, b.module, b.provider); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "PRAGMA user_version=54"); e != nil {
		return e
	}
	return tx.Commit()
}

// install checks the expected state, starts the candidate module (startup
// check bound to this provider's identity) before any write, then commits
// atomically. wanted decides the activation from whether a package already
// existed. The caller owns the returned engine and closes it unless kept;
// no failed candidate changes the database.
func (h providerPackageHost) install(ctx context.Context, pack packageformat.Package, expected string, rollback bool, wanted func(exists bool) bool) (*runtime.Engine, bool, error) {
	current, exists, err := h.checkMutation(ctx, pack, expected, rollback)
	if err != nil {
		return nil, false, err
	}
	candidate, err := prepareProviderEngineFor(ctx, h.provider, pack.Manifest.Descriptor, pack.Code, true)
	if err != nil {
		return nil, false, err
	}
	enabled := wanted(exists)
	tx, err := h.db.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		if h.guard != nil {
			var allowed bool
			allowed, err = h.guard(ctx, tx, enabled)
			enabled = enabled && allowed
		}
		if err == nil && h.migrate != nil {
			err = h.migrate(ctx, tx)
		}
	}
	if err == nil {
		err = h.commit(ctx, tx, pack, current, enabled, rollback)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		_ = candidate.Close()
		return nil, false, err
	}
	return candidate, enabled, nil
}

// activation predicts, for a preview, whether install would leave the module
// active: the same wanted rule and guard, read in a transaction that is
// rolled back. It grants nothing; install decides again when it writes.
func (h providerPackageHost) activation(ctx context.Context, wanted func(exists bool) bool) (bool, error) {
	_, err := h.installed(ctx)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	enabled := wanted(err == nil)
	if h.guard == nil || h.db == nil {
		return enabled, nil
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	allowed, err := h.guard(ctx, tx, enabled)
	return enabled && allowed, err
}

// uninstall removes the package in one transaction; extra lets the adapter
// keep data it still consumes (in the same transaction).
func (h providerPackageHost) uninstall(ctx context.Context, checksum string, extra func(*sql.Tx) error) error {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = h.remove(ctx, tx, checksum); err != nil {
		return err
	}
	if extra != nil {
		if err = extra(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// remove deletes the package whose checksum is expected, disables the
// provider and unregisters its module. Settings, credentials, consents and
// the shared catalogue are kept: other consumers may still read them.
func (h providerPackageHost) remove(ctx context.Context, tx *sql.Tx, checksum string) error {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT archive FROM provider_packages WHERE id=? AND checksum=?`, h.provider, checksum).Scan(&raw); err != nil {
		return errors.New("Paquet absent ou modifié. Actualisez la liste.")
	}
	moduleID := ""
	if pack, _, err := h.parse(raw); err == nil {
		moduleID = pack.Manifest.Descriptor.ID
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM provider_packages WHERE id=? AND checksum=?`, h.provider, checksum)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("Paquet absent ou modifié. Actualisez la liste.")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE provider_runtime SET enabled=0 WHERE id=?`, h.provider); err != nil {
		return err
	}
	if moduleID == "" {
		return nil
	}
	return removeRegisteredModule(ctx, tx, moduleID)
}
