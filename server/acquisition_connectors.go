package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
	"mosaune/extensionkit/packageformat"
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
