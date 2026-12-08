package main

import (
	"context"
	"database/sql"
	"errors"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/transport"
)

var errProviderAccessDenied = errors.New("L’accès en ligne de ce fournisseur est retiré. Un administrateur peut le rétablir dans les accès de l’extension. Les fiches enregistrées restent disponibles.")

// Only trusted host adapters may bind a provider's grants to its operation
// lifecycle. A manifest or registry row alone cannot expose a permission switch.
type MetadataAuthorizationProvider interface {
	ServiceAccess() providerServiceAccess
}

type providerServiceAccess struct {
	db        *sql.DB
	owner     string
	lifecycle *providerLifecycle
	services  []extensionServiceView
	// sources: the declared sources of a package served by the generic
	// adapter, consented one by one under the module switch. nil for an
	// adapter without per-source consent.
	sources []transport.Source
	// provider: the installed package that declares these sources.
	provider string
}

// authorizationView is the access state shown to the administrator: the
// module switch, and the consent of each declared source.
type authorizationView struct {
	authorization.State
	Sources []sourceConsentView `json:"sources,omitempty"`
}

func (a providerServiceAccess) view(ctx context.Context) (authorizationView, error) {
	state, err := a.read(ctx)
	if err != nil || a.sources == nil {
		return authorizationView{State: state}, err
	}
	stored, err := readSourceConsents(ctx, a.db, a.owner)
	if err != nil {
		return authorizationView{}, err
	}
	granted := consentedSources(stored, a.sources)
	on := a.allows(state)
	view := authorizationView{State: state, Sources: []sourceConsentView{}}
	for _, s := range a.sources {
		_, ok := granted[s.ID]
		view.Sources = append(view.Sources, sourceConsentView{ID: s.ID, Destinations: sourceDestinations(s), Granted: on && ok})
	}
	return view, nil
}

func (a providerServiceAccess) valid() bool {
	if a.db == nil || a.lifecycle == nil || len(a.services) == 0 {
		return false
	}
	services := make([]protocol.ServiceRequirement, 0, len(a.services))
	for _, s := range a.services {
		services = append(services, protocol.ServiceRequirement{Name: s.Name, Operations: s.Operations})
	}
	return (protocol.Descriptor{ID: a.owner, Version: "1.0.0", Capabilities: []string{"host.authorization.v1"}, Services: services}).Validate() == nil
}

func (a providerServiceAccess) read(ctx context.Context) (authorization.State, error) {
	if !a.valid() {
		return authorization.State{}, authorization.ErrInvalid
	}
	state, err := (authorization.SQLStore{DB: a.db}).Read(ctx, a.owner)
	if err != nil {
		return authorization.State{}, err
	}
	// Preserve the storage revision, but never offer a switch for an operation
	// that this host adapter cannot enforce. Apply still validates raw input.
	filter := func(services []protocol.ServiceRequirement) []protocol.ServiceRequirement {
		out := []protocol.ServiceRequirement{}
		for _, s := range services {
			ops := []string{}
			for _, known := range a.services {
				if known.Name == s.Name {
					for _, op := range s.Operations {
						for _, supported := range known.Operations {
							if op == supported {
								ops = append(ops, op)
							}
						}
					}
				}
			}
			if len(ops) > 0 {
				out = append(out, protocol.ServiceRequirement{Name: s.Name, Operations: ops})
			}
		}
		return out
	}
	state.Requested, state.Granted = filter(state.Requested), filter(state.Granted)
	return state, nil
}

func (a providerServiceAccess) allows(state authorization.State) bool {
	for _, s := range a.services {
		for _, op := range s.Operations {
			if !state.Allows(s.Name, op) {
				return false
			}
		}
	}
	return true
}

// Persist first, then cancel leases under the same lock used by providerCommit.
// Failed writes leave both current calls and effective permissions unchanged.
func (a providerServiceAccess) apply(ctx context.Context, patch authorization.Patch) error {
	return a.applySources(ctx, patch, nil)
}

// applySources also records the consented sources of a generic package.
// sources nil grants every declared source with the module switch (the
// meaning of the single switch before per-source consent); a list grants
// exactly those. Withdrawing any consent stops the module's current calls.
func (a providerServiceAccess) applySources(ctx context.Context, patch authorization.Patch, sources *[]string) error {
	if !a.valid() || a.sources == nil && sources != nil {
		return authorization.ErrInvalid
	}
	for _, requested := range patch.Granted {
		for _, op := range requested.Operations {
			found := false
			for _, supported := range a.services {
				if supported.Name == requested.Name {
					for _, known := range supported.Operations {
						if known == op {
							found = true
						}
					}
				}
			}
			if !found {
				return authorization.ErrInvalid
			}
		}
	}
	a.lifecycle.changes.Lock()
	defer a.lifecycle.changes.Unlock()
	a.lifecycle.mu.Lock()
	defer a.lifecycle.mu.Unlock()
	if a.lifecycle.closed { // replaced adapter: same owner, but its memory is gone
		return errProviderReplaced
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	store := authorization.SQLStore{DB: tx}
	if err = store.Apply(ctx, a.owner, patch); err != nil {
		return err
	}
	state, err := store.Read(ctx, a.owner)
	if err != nil {
		return err
	}
	var consented map[string]string
	if a.sources != nil {
		// The consent applies to the sources of the installed package, read in
		// this transaction (#24): an access resolved before an update refuses
		// instead of granting destinations nobody was shown.
		installed, e := installedSourceFingerprints(ctx, tx, a.provider)
		if e != nil {
			return e
		}
		if !sameSources(installed, a.sources) {
			return errProviderReplaced
		}
		chosen, e := sourceChoice(a.sources, a.allows(state), sources)
		if e != nil {
			return e
		}
		if err = writeSourceConsents(ctx, tx, a.owner, a.sources, chosen); err != nil {
			return err
		}
		stored, e := readSourceConsents(ctx, tx, a.owner)
		if e != nil {
			return e
		}
		consented = consentedSources(stored, a.sources)
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	a.lifecycle.accessDenied = !a.allows(state)
	withdrawn := false
	if a.sources != nil {
		for id, fp := range a.lifecycle.sources {
			if consented[id] != fp {
				withdrawn = true
			}
		}
		a.lifecycle.sources = consented
	}
	// Withdrawing one source stops every current call of the module (owner's
	// decision, E3 lot 3): simple, and no call outlives a consent it used.
	if a.lifecycle.accessDenied || withdrawn {
		cause := errProviderAccessDenied
		if !a.lifecycle.accessDenied {
			cause = errSourceAccessDenied
		}
		for _, cancel := range a.lifecycle.calls {
			cancel(cause)
		}
	}
	return nil
}

// Called during startup, before the provider is made available to requests.
func (a providerServiceAccess) load(ctx context.Context) error {
	state, err := a.read(ctx)
	if err != nil {
		return err
	}
	var consented map[string]string
	if a.sources != nil {
		stored, err := readSourceConsents(ctx, a.db, a.owner)
		if err != nil {
			return err
		}
		consented = consentedSources(stored, a.sources)
	}
	a.lifecycle.mu.Lock()
	defer a.lifecycle.mu.Unlock()
	a.lifecycle.accessDenied = !a.allows(state)
	a.lifecycle.sources = consented
	return nil
}

func (c *catalog) authorizationFor(owner string) (providerServiceAccess, bool) {
	for _, provider := range c.metadataProviders() {
		if managed, ok := provider.(MetadataAuthorizationProvider); ok {
			access := managed.ServiceAccess()
			if access.owner == owner {
				return access, access.valid()
			}
		}
	}
	return providerServiceAccess{}, false
}

func (c *catalog) serviceViews(d protocol.Descriptor) []extensionServiceView {
	views := []extensionServiceView{}
	access, ok := c.authorizationFor(d.ID)
	if !ok {
		return views
	}
	for _, requested := range d.Services {
		for _, known := range access.services {
			if requested.Name == known.Name {
				view := known
				view.Operations = []string{}
				for _, op := range requested.Operations {
					for _, supported := range known.Operations {
						if op == supported {
							view.Operations = append(view.Operations, op)
						}
					}
				}
				if len(view.Operations) > 0 {
					views = append(views, view)
				}
			}
		}
	}
	return views
}
