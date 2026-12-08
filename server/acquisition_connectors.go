package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
	"mosaune/extensionkit/modules"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
)

// Connector declarations (E3 lot 4a, core 0.0.134). The request component
// declares its connectors; the host keeps addresses, keys, the authentication
// header and every network bound. Owner decisions (8 December 2026): one
// active connector per media kind, an address entered by the administrator is
// the network consent, and a connector outside the historical list (Radarr,
// Sonarr) needs a component signed by a trusted key.

const connectorsCore = "0.0.134"

var errUnsignedConnector = errors.New("Ce composant de demandes n’est pas signé par une clé reconnue : il ne peut déclarer que les connecteurs historiques (Radarr, Sonarr).")

// componentSigned reports whether an executable archive carries a signature
// from one of the trusted publisher keys (the official key alone by default).
func (c *catalog) componentSigned(p packageformat.Executable) bool {
	keys := []ed25519.PublicKey{}
	for _, k := range c.providerTrust() {
		keys = append(keys, k.Key)
	}
	return p.SignedBy(keys) >= 0
}

// readAcquisitionConnectors returns the connectors a request component may
// serve. A component written for an older core declares nothing: it keeps the
// frozen historical list. A historical name keeps its exact meaning for every
// component (checked by the contract), so no component can take over the
// settings of Radarr or Sonarr by reusing the name.
func readAcquisitionConnectors(ctx context.Context, r *cataloguer, minCore string, trusted bool) ([]a.ConnectorDeclaration, error) {
	if packageformat.Compare(minCore, connectorsCore) < 0 {
		return a.Historical(), nil
	}
	var list a.Connectors
	if err := r.call(ctx, "describe-connectors", struct{}{}, &list); err != nil {
		return nil, errors.New("Le composant de demandes doit déclarer ses connecteurs.")
	}
	if err := list.Validate(); err != nil {
		return nil, errors.New("Connecteurs déclarés invalides. Radarr et Sonarr gardent leur sens d’origine.")
	}
	if !trusted && !list.OnlyHistorical() {
		return nil, errUnsignedConnector
	}
	return list.Connectors, nil
}

// connectorQuery names a connector to the component. Only a declared,
// non-historical connector carries its model; a historical one never does.
func connectorQuery(d a.ConnectorDeclaration) a.TransportQuery {
	q := a.TransportQuery{Connector: d.ID}
	if !a.HistoricalID(d.ID) {
		q.Model = d.Model
	}
	return q
}

// E3 lot 4b (core 0.0.135): routes, forms, previews, submissions and tracking
// serve the connectors declared by the active request component. A connector
// absent from that declaration can neither be read nor written. Each kind is
// served by the one declared connector the administrator enabled; the host
// never picks another one in its place.

// previewQuery asks the component to prepare a request with a connector. A
// historical connector keeps the kind-only query of older components.
func previewQuery(d a.ConnectorDeclaration, season int) a.PreviewQuery {
	q := a.PreviewQuery{Kind: d.Kind, Season: season}
	if t := connectorQuery(d); t.Model != "" {
		q.Connector, q.Model = t.Connector, t.Model
	}
	return q
}

// previewChecks are the preparations checked before installation: each
// declared connector, with a whole series and with one season.
func previewChecks(declared []a.ConnectorDeclaration) []a.PreviewQuery {
	out := []a.PreviewQuery{}
	for _, d := range declared {
		out = append(out, previewQuery(d, -1))
		if d.Kind == "series" {
			out = append(out, previewQuery(d, 1))
		}
	}
	return out
}

// acquisitionKinds are the media kinds a request connector may serve: one per
// behaviour model of the contract.
var acquisitionKinds = []string{"films", "series"}

var errUndeclaredConnector = errors.New("Ce connecteur n’est pas déclaré par le composant de demandes actif.")

// activeAcquisitionConnectors reads the declaration of the request component a
// session runs. Trust and minimum core come from the stored archive, checked
// against the code the session runs, so an unsigned component cannot declare
// at run time what installation refused. Factory code has no archive: the
// bundled build is trusted; factory code left by an older core keeps the
// historical list when it predates declarations.
func (c *catalog) activeAcquisitionConnectors(ctx context.Context, descriptor protocol.Descriptor, code []byte) ([]a.ConnectorDeclaration, error) {
	_, bundled, err := modules.Lookup("acquisition")
	if err != nil {
		return nil, err
	}
	var archive []byte
	if c != nil {
		if err = c.db.QueryRowContext(ctx, `SELECT archive FROM recognition_packages WHERE id=? AND kind='acquisition'`, descriptor.ID).Scan(&archive); err != nil {
			return nil, errors.New("Composant de demandes absent. Réinstallez-le.")
		}
	}
	minCore, trusted := "", false
	if len(archive) > 0 {
		p, err := packageformat.ParseExecutable(archive, version)
		if err != nil || !bytes.Equal(p.Code, code) {
			return nil, errors.New("Composant de demandes endommagé. Réinstallez-le.")
		}
		minCore, trusted = p.Manifest.MinCore, c.componentSigned(p)
	} else if bytes.Equal(code, bundled) {
		minCore, trusted = connectorsCore, true
	}
	r, err := loadFactProjector(ctx, descriptor, code, a.Capability)
	if err != nil {
		return nil, err
	}
	defer r.engine.Close()
	if minCore == "" {
		var list a.Connectors
		if r.call(ctx, "describe-connectors", struct{}{}, &list) != nil {
			return a.Historical(), nil
		}
		minCore = connectorsCore
	}
	return readAcquisitionConnectors(ctx, r, minCore, trusted)
}

// declared returns the declaration of a connector of the session's component.
func (s *acquisitionSession) declared(id string) (a.ConnectorDeclaration, bool) {
	for _, d := range s.connectors {
		if d.ID == id {
			return d, true
		}
	}
	return a.ConnectorDeclaration{}, false
}

// declaration is the declaration of the client's connector in the open session.
func (client arrClient) declaration(ctx context.Context) (a.ConnectorDeclaration, error) {
	s, ok := ctx.Value(acquisitionSessionKey{}).(*acquisitionSession)
	if !ok || s.owner != client.config.owner {
		return a.ConnectorDeclaration{}, errors.New("Session de demandes absente.")
	}
	d, ok := s.declared(client.config.ID)
	if !ok {
		return d, errUndeclaredConnector
	}
	return d, nil
}

func (client arrClient) transportQuery(ctx context.Context) (a.TransportQuery, error) {
	d, err := client.declaration(ctx)
	if err != nil {
		return a.TransportQuery{}, err
	}
	return connectorQuery(d), nil
}

// sessionConnector opens (or reuses) a session and returns the declaration
// of a connector the caller may use for an allowed kind.
func (c *catalog) sessionConnector(ctx context.Context, id string, allowed func(string) bool) (context.Context, func(), a.ConnectorDeclaration, error) {
	ctx, done, err := (arrClient{arrConfig{owner: c}}).openSession(ctx)
	if err != nil {
		return ctx, done, a.ConnectorDeclaration{}, err
	}
	d, ok := ctx.Value(acquisitionSessionKey{}).(*acquisitionSession).declared(id)
	if !ok || !allowed(d.Kind) {
		return ctx, done, d, errUndeclaredConnector
	}
	return ctx, done, d, nil
}

// activeConnector returns the connector serving a kind: the one declared
// connector of that kind the administrator enabled. With none, or with more
// than one (an older choice declared again), no connector serves the kind.
func (c *catalog) activeConnector(ctx context.Context, kind string) (a.ConnectorDeclaration, arrConfig, error) {
	s, ok := ctx.Value(acquisitionSessionKey{}).(*acquisitionSession)
	if !ok || s.owner != c {
		return a.ConnectorDeclaration{}, arrConfig{}, errors.New("Session de demandes absente.")
	}
	var found a.ConnectorDeclaration
	var cfg arrConfig
	n := 0
	for _, d := range s.connectors {
		if d.Kind != kind {
			continue
		}
		v, err := c.arrConfig(ctx, d.ID)
		if err != nil {
			return found, cfg, err
		}
		if v.Enabled {
			found, cfg, n = d, v, n+1
		}
	}
	if n == 0 {
		return found, cfg, errors.New("Activez un connecteur pour ce type de média dans Réglages → Téléchargements.")
	}
	if n > 1 {
		return a.ConnectorDeclaration{}, arrConfig{}, errors.New("Plusieurs connecteurs sont actifs pour ce type de média. Mettez-en un en pause dans Réglages → Téléchargements.")
	}
	return found, cfg, nil
}

// otherActiveConnector names another declared connector already enabled for
// the same kind: enabling a second one is refused, never resolved silently.
func (c *catalog) otherActiveConnector(ctx context.Context, d a.ConnectorDeclaration) (string, error) {
	s, ok := ctx.Value(acquisitionSessionKey{}).(*acquisitionSession)
	if !ok || s.owner != c {
		return "", errors.New("Session de demandes absente.")
	}
	for _, other := range s.connectors {
		if other.ID == d.ID || other.Kind != d.Kind {
			continue
		}
		v, err := c.arrConfig(ctx, other.ID)
		if err != nil {
			return "", err
		}
		if v.Enabled {
			return other.Label, nil
		}
	}
	return "", nil
}
