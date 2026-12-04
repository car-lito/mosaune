package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"regexp"
)

// Trusted host adapters own startup/shutdown. The catalogue neither constructs
// a concrete provider nor reads its private runtime settings.
type metadataProviderRuntime interface {
	MetadataProvider
	StartMetadataProvider(context.Context) error
	CloseMetadataProvider() error
}

type metadataProviderFactory struct {
	InstallDefault func(context.Context, *sql.Tx) error
	ID             string
	Create         func(*catalog) (metadataProviderRuntime, error)
	// Serves, when set, reports whether a composed adapter still runs the
	// package installed in its slot. An approved slot may accept packages of
	// two adapters (TMDB: tmdb.v1 releases and official metadata.v1 releases);
	// after a change of adapter, Create builds the right one.
	Serves func(*catalog, MetadataProvider) bool
}

var testOfficialTrust func() []trustedKey

// officialKeys are the keys trusted for the packages of approved adapter
// slots: only the official keys, never community keys.
func (c *catalog) officialKeys() []trustedKey {
	if c.officialTrust != nil {
		return c.officialTrust()
	}
	return officialProviderKeys()
}

var errProviderReplaced = errors.New("L’adaptateur de ce fournisseur a été remplacé pendant la demande (mise à jour ou restauration de son paquet). Actualisez puis recommencez ; rien n’a été modifié.")

// recomposeProvider replaces the adapter of an approved slot when its
// installed package now needs the other adapter. The caller holds
// extensionMu. The replaced adapter (already unavailable after the package
// change) is stopped first: its calls are cancelled, and its mutations
// (provider state, module switch, consent) are refused once stopped, inside
// the same critical section as their write; a mutation that committed before
// is finished when Close returns. Only then does the new adapter load the
// stored choices, so it never starts from a state about to change.
func (c *catalog) recomposeProvider(ctx context.Context, id string) error {
	var factory *metadataProviderFactory
	for i := range c.providerFactories {
		if c.providerFactories[i].ID == id {
			factory = &c.providerFactories[i]
		}
	}
	current := c.provider(id)
	if factory == nil || factory.Serves == nil || current == nil || factory.Serves(c, current) {
		return nil
	}
	if p, ok := current.(interface{ CloseMetadataProvider() error }); ok {
		_ = p.CloseMetadataProvider()
	}
	next, err := factory.Create(c)
	if err == nil && (nilProvider(next) || next.Info().ID != id) {
		err = fmt.Errorf("Identité du fournisseur %s incohérente.", id)
	}
	if err == nil {
		err = next.StartMetadataProvider(ctx)
	}
	if err != nil {
		if !nilProvider(next) {
			_ = next.CloseMetadataProvider()
		}
		return fmt.Errorf("Le fournisseur %s doit être relancé : redémarrez Mosaune. %w", id, err)
	}
	c.providersMu.Lock()
	defer c.providersMu.Unlock()
	for i, p := range c.providers {
		if p == current {
			c.providers[i] = next
		}
	}
	return nil
}

var providerRegistrationID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func nilProvider(p metadataProviderRuntime) bool {
	if p == nil {
		return true
	}
	v := reflect.ValueOf(p)
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	}
	return false
}

func (c *catalog) startMetadataProviders(ctx context.Context, factories []metadataProviderFactory) error {
	if len(c.metadataProviders()) != 0 {
		return errors.New("Les fournisseurs sont déjà démarrés.")
	}
	if err := validateProviderFactories(factories); err != nil {
		return err
	}
	started := []MetadataProvider{}
	fail := func(err error) error { return errors.Join(err, closeMetadataProviders(started)) }
	for _, f := range factories {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		p, err := f.Create(c)
		if !nilProvider(p) {
			started = append(started, p)
		}
		if err != nil {
			return fail(fmt.Errorf("Initialisation du fournisseur %s : %w", f.ID, err))
		}
		if nilProvider(p) || p.Info().ID != f.ID {
			return fail(fmt.Errorf("Identité du fournisseur %s incohérente.", f.ID))
		}
		if err = p.StartMetadataProvider(ctx); err != nil {
			return fail(fmt.Errorf("Démarrage du fournisseur %s : %w", f.ID, err))
		}
	}
	// Installed provider packages run through the generic adapter. They are
	// administrator data, not adapters: the provider selection does not list
	// them, and an unreadable package stays visible but unavailable.
	generic, err := c.installedGenericProviders(ctx)
	if err != nil {
		return fail(err)
	}
	for _, p := range generic {
		started = append(started, p)
		if err = p.StartMetadataProvider(ctx); err != nil {
			return fail(fmt.Errorf("Démarrage du fournisseur %s : %w", p.id, err))
		}
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	// Publish only the complete composition; failed startup leaves no providers.
	c.providersMu.Lock()
	c.providers = started
	c.providerFactories = append([]metadataProviderFactory(nil), factories...)
	c.providersMu.Unlock()
	return nil
}

// addGenericProvider publishes a provider installed at runtime. The caller
// holds extensionMu and has checked that the identity is free.
func (c *catalog) addGenericProvider(p *genericProvider) {
	c.providersMu.Lock()
	defer c.providersMu.Unlock()
	c.providers = append(c.providers, p)
}

func closeMetadataProviders(providers []MetadataProvider) error {
	var errs []error
	for i := len(providers) - 1; i >= 0; i-- {
		if p, ok := providers[i].(interface{ CloseMetadataProvider() error }); ok {
			errs = append(errs, p.CloseMetadataProvider())
		}
	}
	return errors.Join(errs...)
}

func validateProviderFactories(factories []metadataProviderFactory) error {
	if len(factories) > 128 {
		return errors.New("Trop de fournisseurs.")
	}
	seen := map[string]bool{}
	// Validate composition before any constructor can allocate resources.
	for _, f := range factories {
		if !providerRegistrationID.MatchString(f.ID) || f.Create == nil || seen[f.ID] {
			return errors.New("Composition des fournisseurs invalide.")
		}
		seen[f.ID] = true
	}
	return nil
}
