package main

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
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
	return []trustedKey{{Label: "Clé de développement Mosaune", Key: trustedProviderKey()}}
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
	return err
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
