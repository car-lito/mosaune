package main

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/authorization"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"mosaune/extensionkit/configuration"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	bundled "mosaune/extensionkit/providers/tmdb"
	runtime "mosaune/extensionkit/runtime"
	"mosaune/resources"
	"slices"
	"strings"
	"time"
)

var providerPublicKey = resources.ProviderPublicKey

func trustedProviderKey() ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(providerPublicKey))
	if err != nil || len(key) != ed25519.PublicKeySize {
		panic("invalid provider trust key")
	}
	return key
}
func migrateProviderPackages(db *sql.DB) error {
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v >= 12 {
		return nil
	}
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS provider_packages(id TEXT PRIMARY KEY,archive BLOB NOT NULL,checksum TEXT NOT NULL,previous BLOB,previous_checksum TEXT NOT NULL DEFAULT ''); PRAGMA user_version=12;`)
	return err
}

// replaced reports a stopped adapter (replaced by a recomposition, or shut
// down): it accepts no mutation any more.
func (p *tmdbProvider) replaced() bool {
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	return p.state.closed
}

func (p *tmdbProvider) packageKey() ed25519.PublicKey {
	if p.extension.key != nil {
		return p.extension.key
	}
	return trustedProviderKey()
}

// packageHost: TMDB uses the generic installer with the profile of its slot
// (tmdb.v1 releases, and metadata.v1 releases with the official identity),
// official keys only; a test key, when set, replaces them.
func (p *tmdbProvider) packageHost() providerPackageHost {
	keys := officialProviderKeys
	if p.keys != nil {
		keys = p.keys
	}
	if p.extension.key != nil {
		keys = func() []trustedKey { return []trustedKey{{Label: "Clé de test", Key: p.extension.key}} }
	}
	return providerPackageHost{db: p.db, provider: bundled.ProviderID, validate: bundled.PackageProfile, keys: keys}
}
func (p *tmdbProvider) installedPackage(ctx context.Context) (packageformat.Package, error) {
	return p.packageHost().installed(ctx)
}
func (p *tmdbProvider) packageState(ctx context.Context) (providerPackageState, error) {
	return p.packageHost().state(ctx, p.extensionStatus())
}
func prepareProviderEngine(ctx context.Context, d protocol.Descriptor, code []byte, health bool, savedChoices ...map[string]string) (*runtime.Engine, error) {
	return prepareProviderEngineFor(ctx, "tmdb", d, code, health, savedChoices...)
}

// prepareProviderEngineFor loads a provider module; its health check must
// report the module version and the provider identity it is installed for.
func prepareProviderEngineFor(ctx context.Context, provider string, d protocol.Descriptor, code []byte, health bool, savedChoices ...map[string]string) (*runtime.Engine, error) {
	limits := extensionLimits()
	limits.Modules = 1
	limits.Timeout = 15 * time.Second
	// An image workflow step carries one JSON reply (visual.MaxBody) to the
	// module, as the music component's input limit already allows.
	if slices.Contains(d.Capabilities, visual.Capability) {
		limits.InputBytes = 1 << 20
	}
	// The request bounds the wait for an engine slot (#29); a started provider
	// engine is long-lived and does not end with that request.
	engine, err := runtime.NewWithLifetime(ctx, context.Background(), limits)
	if err == nil {
		err = engine.Load(ctx, d, code)
	}
	if err == nil {
		var choices map[string]string
		if len(savedChoices) > 0 {
			choices = savedChoices[0]
		}
		err = engine.EnableWithProviders(d.ID, choices)
	}
	if err == nil && health {
		// Health checks have no service grants, network, credentials or catalogue.
		// The 3 s bound starts once the check is admitted: waiting for room in
		// the shared budget is not a module defect (#29).
		check := runtime.WithRunTimeout(ctx, 3*time.Second)
		var result runtime.Result
		result, err = engine.Call(check, d.ID, protocol.Request{Protocol: 1, ID: "package-check", Capability: packageformat.HealthCapability, Operation: "check", Payload: json.RawMessage(`{}`)})
		if err == nil {
			var reply struct {
				Version  string `json:"version"`
				Provider string `json:"provider"`
			}
			if result.Response.Error != nil || protocol.DecodeOne(result.Response.Result, &reply) != nil || reply.Version != d.Version || reply.Provider != provider {
				err = errors.New("test de démarrage du fournisseur non concluant")
			}
		}
	}
	if err != nil {
		if engine != nil {
			_ = engine.Close()
		}
		return nil, extensionFailure(ctx, err, errors.New("Le nouveau module ne démarre pas correctement. La version précédente reste inchangée."))
	}
	return engine, nil
}
func (p *tmdbProvider) effectiveEngine(ctx context.Context) (*runtime.Engine, error) {
	pack, err := p.installedPackage(ctx)
	if err == nil {
		entry, _, e := p.registeredPackage(ctx, pack)
		if e != nil {
			return nil, e
		}
		if !entry.Enabled {
			return nil, errors.New("Le paquet n’est pas activé dans le registre. Actualisez son choix de moteur.")
		}
		return prepareProviderEngine(ctx, pack.Manifest.Descriptor, pack.Code, true, entry.Choices)
	}
	if err != sql.ErrNoRows {
		return nil, errors.New("Paquet installé illisible. Utilisez le mode de secours ou restaurez le fournisseur.")
	}
	return nil, errors.New("Le paquet TMDB est absent. Réinstallez-le depuis le catalogue des extensions.")
}

// packageActivation predicts the installation's activation (an update keeps
// the current state) for the preview.
func (p *tmdbProvider) packageActivation(ctx context.Context) (bool, error) {
	p.extension.mu.Lock()
	enabled := p.extension.enabled
	p.extension.mu.Unlock()
	return p.packageHost().activation(ctx, func(exists bool) bool { return exists && enabled })
}

// Installation is serialized with activation and calls. Preparation happens
// before the single atomic replacement; no failed candidate changes the DB.
func (p *tmdbProvider) installPackage(ctx context.Context, pack packageformat.Package, expected string, rollback bool) error {
	select {
	case p.extension.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.extension.gate }()
	p.extension.mu.Lock()
	defer p.extension.mu.Unlock()
	// Close stops the lifecycle, then waits for extension.mu: a package change
	// is refused here, or committed before a replacing adapter loads it (#10).
	if p.replaced() {
		return errProviderReplaced
	}
	if p.extension.blocked != nil && p.extension.blocked() {
		return errors.New("Quittez le mode de secours pour installer ou restaurer un module.")
	}
	// The pilot format requires exactly tmdb.api.v1/get for both engines.
	candidate, enabled, err := p.packageHost().install(ctx, pack, expected, rollback, func(exists bool) bool { return exists && p.extension.enabled })
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = candidate.Close()
		}
	}()
	if p.extension.engine != nil {
		_ = p.extension.engine.Close()
		p.extension.engine = nil
	}
	if servedByGeneric(pack.Manifest) {
		// Official migration: the stored package now runs on the generic
		// adapter. This adapter stops serving; the catalogue recomposes the slot
		// from the stored choices.
		p.extension.installed, p.extension.enabled = true, false
		p.setModuleAvailable(false)
		return nil
	}
	p.extension.installed = true
	p.extension.enabled = enabled
	p.setModuleAvailable(enabled)
	if enabled {
		p.extension.engine = candidate
		keep = true
	}
	return nil
}
func (p *tmdbProvider) removePackage(ctx context.Context, checksum string) error {
	// Closing the engine cancels its current work; credentials and media belong
	// to the shared host settings/catalogue and must not be deleted.
	p.extension.mu.Lock()
	defer p.extension.mu.Unlock()
	if p.replaced() {
		return errProviderReplaced
	}
	err := p.packageHost().uninstall(ctx, checksum, func(tx *sql.Tx) error {
		// Also when the stored archive could not be read any more.
		if err := removeRegisteredProvider(ctx, tx); err != nil {
			return err
		}
		// The host connection adapter still consumes these settings. Preserve consent
		// and credentials until that remaining consumer has itself been extracted.
		if err := registerProviderSettings(ctx, configuration.SQLStore{DB: tx}, bundled.Settings()); err != nil {
			return err
		}
		return (authorization.SQLStore{DB: tx}).Register(ctx, bundled.Descriptor())
	})
	if err != nil {
		return err
	}
	p.extension.installed = false
	p.extension.enabled = false
	p.setModuleAvailable(false)
	if p.extension.engine != nil {
		_ = p.extension.engine.Close()
		p.extension.engine = nil
	}
	return nil
}
