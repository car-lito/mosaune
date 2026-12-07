package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync"
)

var errProviderModuleUnavailable = errors.New("Module fournisseur indisponible. Activez ou réinstallez son paquet dans Extensions ; aucun moteur de remplacement n’est utilisé.")

var errProviderStopped = errors.New("Fournisseur arrêté.")

var errProviderDisabled = errors.New("Fournisseur désactivé. Les informations déjà enregistrées restent disponibles.")

// Optional host-owned lifecycle, independent of the provider's execution engine.
// A lease covers a whole operation, including persistence of its result.
type providerLifecycle struct {
	changes           sync.Mutex
	mu                sync.Mutex
	closed            bool
	disabled          bool
	accessDenied      bool
	moduleUnavailable bool
	// sources: consented sources (id → destinations fingerprint) of a
	// package served by the generic adapter; nil until loaded (no source
	// allowed). See provider_source_consents.go.
	sources map[string]string
	next    uint64
	calls   map[uint64]context.CancelCauseFunc
}
type lifecycleProvider interface{ lifecycle() *providerLifecycle }
type providerStateManager interface {
	MetadataProvider
	lifecycleProvider
	setProviderEnabled(context.Context, bool) error
}
type providerLease struct{ owner *providerLifecycle }
type providerLeaseKey struct{}

func providerAvailable(p MetadataProvider) bool {
	if !providerModuleAvailable(context.Background(), p) {
		return false
	}
	if managed, ok := p.(lifecycleProvider); ok {
		s := managed.lifecycle()
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.closed && !s.disabled && !s.accessDenied && !s.moduleUnavailable
	}
	return true
}

func providerEnabled(p MetadataProvider) bool {
	if !providerModuleAvailable(context.Background(), p) {
		return false
	}
	if managed, ok := p.(lifecycleProvider); ok {
		s := managed.lifecycle()
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.disabled
	}
	return true
}
func beginProviderState(ctx context.Context, p MetadataProvider) (context.Context, func(), error) {
	managed, ok := p.(lifecycleProvider)
	if !ok {
		return ctx, func() {}, ctx.Err()
	}
	s := managed.lifecycle()
	if lease, ok := ctx.Value(providerLeaseKey{}).(providerLease); ok && lease.owner == s {
		return ctx, func() {}, context.Cause(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ctx, func() {}, errProviderStopped
	}
	if s.disabled {
		return ctx, func() {}, errProviderDisabled
	}
	if s.accessDenied {
		return ctx, func() {}, errProviderAccessDenied
	}
	if s.moduleUnavailable {
		return ctx, func() {}, errProviderModuleUnavailable
	}
	if ctx.Err() != nil {
		return ctx, func() {}, context.Cause(ctx)
	}
	call, cancel := context.WithCancelCause(ctx)
	s.next++
	id := s.next
	if s.calls == nil {
		s.calls = map[uint64]context.CancelCauseFunc{}
	}
	s.calls[id] = cancel
	return context.WithValue(call, providerLeaseKey{}, providerLease{s}), func() { s.mu.Lock(); delete(s.calls, id); s.mu.Unlock(); cancel(context.Canceled) }, nil
}

// Acquire before opening a write transaction, never while holding one. A disable
// cannot overtake a committing result, and old leases stay cancelled on re-enable.
func commitProviderState(ctx context.Context) (func(), error) {
	if lease, ok := ctx.Value(providerLeaseKey{}).(providerLease); ok {
		lease.owner.mu.Lock()
		if err := context.Cause(ctx); err != nil {
			lease.owner.mu.Unlock()
			return func() {}, err
		}
		if lease.owner.closed {
			lease.owner.mu.Unlock()
			return func() {}, errProviderStopped
		}
		if lease.owner.disabled {
			lease.owner.mu.Unlock()
			return func() {}, errProviderDisabled
		}
		if lease.owner.accessDenied {
			lease.owner.mu.Unlock()
			return func() {}, errProviderAccessDenied
		}
		if lease.owner.moduleUnavailable {
			lease.owner.mu.Unlock()
			return func() {}, errProviderModuleUnavailable
		}
		return lease.owner.mu.Unlock, nil
	}
	return func() {}, ctx.Err()
}
func providerResult[T any](ctx context.Context, p MetadataProvider, run func(context.Context) (T, error)) (T, error) {
	var zero T
	ctx, done, err := beginProvider(ctx, p)
	if err != nil {
		return zero, err
	}
	defer done()
	value, err := run(ctx)
	if cause := context.Cause(ctx); cause != nil {
		return zero, cause
	}
	return value, err
}
func (p *tmdbProvider) lifecycle() *providerLifecycle { return &p.state }
func (p *tmdbProvider) setProviderEnabled(ctx context.Context, enabled bool) error {
	p.state.changes.Lock()
	defer p.state.changes.Unlock()
	p.state.mu.Lock()
	if p.state.closed { // replaced adapter: the write would miss the current one
		p.state.mu.Unlock()
		return errProviderReplaced
	}
	if p.db != nil {
		if _, err := p.db.ExecContext(ctx, `INSERT INTO provider_states(id,enabled) VALUES('tmdb',?) ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled`, enabled); err != nil {
			p.state.mu.Unlock()
			return errors.New("État du fournisseur non enregistré.")
		}
	}
	p.state.disabled = !enabled
	if !enabled {
		for _, cancel := range p.state.calls {
			cancel(errProviderDisabled)
		}
	}
	p.state.mu.Unlock()
	// Release the guest's memory without losing the user's engine preference.
	if !enabled {
		p.extension.mu.Lock()
		if p.extension.engine != nil {
			_ = p.extension.engine.Close()
			p.extension.engine = nil
		}
		p.extension.mu.Unlock()
	}
	return nil
}
func migrateProviderStates(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v >= 14 {
		return nil
	}
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS provider_states(id TEXT PRIMARY KEY,enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1))); PRAGMA user_version=14;`)
	return err
}
func providerStateRoutes(mux *secureMux, c *catalog) {
	mux.HandleFunc("PUT /api/v1/metadata/providers/{provider}/state", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			problem(w, 400, "État requis.")
			return
		}
		// Resolved after reading the request, under the lock held by package
		// changes and adapter recomposition: the adapter changed is the
		// current one (#9).
		c.extensionMu.Lock()
		defer c.extensionMu.Unlock()
		p, ok := c.provider(r.PathValue("provider")).(providerStateManager)
		if !ok {
			problem(w, 404, "Ce fournisseur ne propose pas encore ce réglage.")
			return
		}
		if err := p.setProviderEnabled(r.Context(), *input.Enabled); err != nil {
			status := 500
			if errors.Is(err, errProviderReplaced) {
				status = 409
			}
			problem(w, status, err.Error())
			return
		}
		sendJSON(w, 200, map[string]bool{"enabled": providerEnabled(p)})
	})
}

// Stop is terminal for this in-memory instance, without changing persisted preferences.
func (s *providerLifecycle) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for _, cancel := range s.calls {
		cancel(errProviderStopped)
	}
}
