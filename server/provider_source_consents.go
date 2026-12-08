package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/transport"
	"reflect"
	"sort"
	"strings"
)

// Per-source network consent (E3 lot 3, docs/architecture/E3-AUDIT.md).
//
// A package served by the generic adapter declares its sources
// (transport.Source). The module's service grant (metadata.http.v1/get)
// stays the general switch; on top of it, each source is consented
// separately, for the destinations it declared then (its scope). An update
// never widens a consent: a source keeps it while its destinations stay
// within the consented scope (same or fewer), and a new or widened source
// waits for the administrator. A call to a source without consent is refused
// before any network or cache access.

var errSourceAccessDenied = errors.New("Cette source du fournisseur n’est pas autorisée. Un administrateur peut l’autoriser dans les accès de l’extension ; les fiches enregistrées restent disponibles.")

// sourceScope lists the destinations a consent covers, by role, in canonical
// order: the base address (first request and credential), redirect origins
// and redirect domains. A destination that changes role is a new one.
func sourceScope(s transport.Source) []string {
	out := []string{"base " + s.BaseURL}
	for _, r := range s.Redirects {
		out = append(out, "redirect "+r)
	}
	for _, d := range s.RedirectDomains {
		out = append(out, "domain "+d)
	}
	sort.Strings(out)
	return out
}

// sourceFingerprint identifies the current destinations of a source; the
// adapter compares it at each call with the consent it loaded.
func sourceFingerprint(s transport.Source) string {
	return strings.Join(sourceScope(s), "\n")
}

// sourceDestinations lists what the consent of a source covers, as shown to
// the administrator ("*.name" for a redirect domain).
func sourceDestinations(s transport.Source) []string {
	out := []string{s.BaseURL}
	out = append(out, s.Redirects...)
	for _, d := range s.RedirectDomains {
		out = append(out, "*."+d)
	}
	return out
}

type sourceConsentView struct {
	ID           string   `json:"id"`
	Destinations []string `json:"destinations"`
	Granted      bool     `json:"granted"`
}

type sqlQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type sqlExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// readSourceConsents returns the stored consents of an owner: source →
// consented scope.
func readSourceConsents(ctx context.Context, db sqlQueryer, owner string) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT source,scope FROM provider_source_consents WHERE owner=?`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var source, raw string
		if err = rows.Scan(&source, &raw); err != nil {
			return nil, err
		}
		var scope []string
		if json.Unmarshal([]byte(raw), &scope) != nil {
			continue // unreadable: covers nothing
		}
		out[source] = scope
	}
	return out, rows.Err()
}

// covered reports whether every current destination of the source was
// consented.
func covered(scope []string, s transport.Source) bool {
	known := map[string]bool{}
	for _, d := range scope {
		known[d] = true
	}
	for _, d := range sourceScope(s) {
		if !known[d] {
			return false
		}
	}
	return true
}

// consentedSources keeps the declared sources whose destinations stay within
// their consent: source → current fingerprint.
func consentedSources(stored map[string][]string, sources []transport.Source) map[string]string {
	out := map[string]string{}
	for _, s := range sources {
		if scope, ok := stored[s.ID]; ok && covered(scope, s) {
			out[s.ID] = sourceFingerprint(s)
		}
	}
	return out
}

// writeSourceConsents replaces the consents of an owner by the chosen
// sources, with their current destinations.
func writeSourceConsents(ctx context.Context, tx sqlExecer, owner string, sources []transport.Source, chosen map[string]bool) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_source_consents WHERE owner=?`, owner); err != nil {
		return err
	}
	for _, s := range sources {
		if chosen[s.ID] {
			scope, _ := json.Marshal(sourceScope(s))
			if _, err := tx.ExecContext(ctx, `INSERT INTO provider_source_consents(owner,source,scope) VALUES(?,?,?)`, owner, s.ID, string(scope)); err != nil {
				return err
			}
		}
	}
	return nil
}

// sourceChoice validates the sources an administrator grants. nil means
// "every declared source", the meaning of the single module switch before
// per-source consent; an empty list grants none.
func sourceChoice(sources []transport.Source, granted bool, requested *[]string) (map[string]bool, error) {
	chosen := map[string]bool{}
	if !granted {
		if requested != nil && len(*requested) > 0 {
			return nil, authorization.ErrInvalid // a source without the module switch
		}
		return chosen, nil
	}
	if requested == nil {
		for _, s := range sources {
			chosen[s.ID] = true
		}
		return chosen, nil
	}
	declared := map[string]bool{}
	for _, s := range sources {
		declared[s.ID] = true
	}
	for _, id := range *requested {
		if !declared[id] || chosen[id] {
			return nil, authorization.ErrInvalid
		}
		chosen[id] = true
	}
	return chosen, nil
}

// declaredFingerprints maps the generic sources of a manifest to their
// destinations fingerprint (empty for another adapter).
func declaredFingerprints(m packageformat.Manifest) map[string]string {
	out := map[string]string{}
	if servedByGeneric(m) && m.Transport != nil {
		for _, s := range m.Transport.Sources {
			out[s.ID] = sourceFingerprint(s)
		}
	}
	return out
}

type sqlRowQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// installedSourceFingerprints reads the generic sources of the package
// installed for this provider (empty when none is installed).
func installedSourceFingerprints(ctx context.Context, db sqlRowQueryer, provider string) (map[string]string, error) {
	var raw []byte
	err := db.QueryRowContext(ctx, `SELECT archive FROM provider_packages WHERE id=?`, provider).Scan(&raw)
	if err == sql.ErrNoRows {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	// The archive was authenticated when it was installed.
	m, ok := archiveManifest(raw)
	if !ok {
		return nil, errors.New("Paquet installé illisible.")
	}
	return declaredFingerprints(m), nil
}

// sameSources reports whether the sources an access was resolved with are
// exactly those of the installed package.
func sameSources(installed map[string]string, sources []transport.Source) bool {
	if len(installed) != len(sources) {
		return false
	}
	for _, s := range sources {
		if fp, ok := installed[s.ID]; !ok || fp != sourceFingerprint(s) {
			return false
		}
	}
	return true
}

// reconcileSourceConsents runs in the package transaction. A fresh install
// starts without any consent. An update keeps the consent of a source whose
// destinations stay within it, narrowed to them (a later widening needs a new
// consent), and drops the others. The authorization revision changes whenever
// the declared sources change, so a form opened before (which listed the
// former sources) refuses a stale save instead of granting unseen ones.
func reconcileSourceConsents(ctx context.Context, tx *sql.Tx, owner string, current, next packageformat.Manifest, fresh bool) error {
	if fresh {
		if _, err := tx.ExecContext(ctx, `DELETE FROM provider_source_consents WHERE owner=?`, owner); err != nil || !servedByGeneric(next) {
			return err
		}
		// A form opened before a removal must not grant the sources of the
		// new package (#24): the revision always changes.
		store := authorization.SQLStore{DB: tx}
		state, err := store.Read(ctx, owner)
		if err != nil {
			return err
		}
		return store.Apply(ctx, owner, authorization.Patch{Revision: &state.Revision, Granted: state.Granted})
	}
	if !servedByGeneric(next) || next.Transport == nil {
		// Consents only apply to the generic adapter; another adapter keeps
		// its own grants and leaves these inert (fingerprints still checked).
		return nil
	}
	stored, err := readSourceConsents(ctx, tx, owner)
	if err != nil {
		return err
	}
	kept := consentedSources(stored, next.Transport.Sources)
	changed := len(kept) != len(stored)
	for id, fp := range kept {
		changed = changed || strings.Join(stored[id], "\n") != fp
	}
	if changed {
		chosen := map[string]bool{}
		for id := range kept {
			chosen[id] = true
		}
		if err = writeSourceConsents(ctx, tx, owner, next.Transport.Sources, chosen); err != nil {
			return err
		}
	} else if reflect.DeepEqual(declaredFingerprints(current), declaredFingerprints(next)) {
		return nil
	}
	store := authorization.SQLStore{DB: tx}
	state, err := store.Read(ctx, owner)
	if err != nil {
		return err
	}
	return store.Apply(ctx, owner, authorization.Patch{Revision: &state.Revision, Granted: state.Granted})
}

// sourceAllowed reports whether a call may use this source: the module's
// sources are managed (loaded) and the source's current destinations are
// consented.
func (s *providerLifecycle) sourceAllowed(source transport.Source) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sources != nil && s.sources[source.ID] == sourceFingerprint(source)
}

// Schema 55: provider_source_consents. A module that has network consent
// today receives the consent of every source of its installed package, with
// their current destinations: nothing is widened, nothing is lost.
func migrateProviderSourceConsents(db *sql.DB) error {
	var v int
	if e := db.QueryRow("PRAGMA user_version").Scan(&v); e != nil {
		return e
	}
	if v >= 55 {
		return nil
	}
	ctx := context.Background()
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS provider_source_consents(owner TEXT NOT NULL,source TEXT NOT NULL,scope TEXT NOT NULL,PRIMARY KEY(owner,source))`); e != nil {
		return e
	}
	rows, e := tx.QueryContext(ctx, `SELECT archive FROM provider_packages ORDER BY id`)
	if e != nil {
		return e
	}
	manifests := []packageformat.Manifest{}
	for rows.Next() {
		var archive []byte
		if e = rows.Scan(&archive); e != nil {
			rows.Close()
			return e
		}
		// Archives were authenticated at installation.
		if m, ok := archiveManifest(archive); ok && servedByGeneric(m) && m.Transport != nil {
			manifests = append(manifests, m)
		}
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	store := authorization.SQLStore{DB: tx}
	for _, m := range manifests {
		state, err := store.Read(ctx, m.Descriptor.ID)
		if err != nil {
			return fmt.Errorf("accords de %s illisibles : %w", m.Descriptor.ID, err)
		}
		if !state.Allows(packageformat.HTTPService, "get") {
			continue
		}
		all := map[string]bool{}
		for _, s := range m.Transport.Sources {
			all[s.ID] = true
		}
		if e = writeSourceConsents(ctx, tx, m.Descriptor.ID, m.Transport.Sources, all); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "PRAGMA user_version=55"); e != nil {
		return e
	}
	return tx.Commit()
}
