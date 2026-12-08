package acquisition

import (
	"errors"
	"regexp"
)

// Connector declarations (core 0.0.134). The request component names its
// connectors; the host keeps the address, the key, the authentication header
// and every network bound. A declaration grants no capability by itself.

// Behaviour models the contract knows how to validate. A connector is checked
// by its model, never by its name.
const (
	ModelFilm   = "film"
	ModelSeries = "series"
)

const ConnectorsVersion = 1

type ConnectorDeclaration struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Model       string `json:"model"`
	Identifiers string `json:"identifiers"`
	Service     string `json:"service"`
}

type Connectors struct {
	Version    int                    `json:"version"`
	Connectors []ConnectorDeclaration `json:"connectors"`
}

// The historical connectors keep their names, settings owners and behaviour.
// Nobody may redeclare one of these names with another meaning.
var historical = []ConnectorDeclaration{
	{ID: "radarr", Label: "Radarr", Kind: "films", Model: ModelFilm, Identifiers: "tmdb", Service: "radarr"},
	{ID: "sonarr", Label: "Sonarr", Kind: "series", Model: ModelSeries, Identifiers: "tvdb", Service: "sonarr"},
}

// Historical returns a copy of the frozen historical list. It is the whole
// list for a component that declares nothing (before core 0.0.134).
func Historical() []ConnectorDeclaration { return append([]ConnectorDeclaration(nil), historical...) }

func historicalDeclaration(id string) (ConnectorDeclaration, bool) {
	for _, d := range historical {
		if d.ID == id {
			return d, true
		}
	}
	return ConnectorDeclaration{}, false
}

// HistoricalID reports whether id is one of the historical connector names.
func HistoricalID(id string) bool { _, ok := historicalDeclaration(id); return ok }

var connectorID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
var namespaceID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// ValidConnectorID bounds a declared name. "plan" is the request component's
// own module suffix (mosaune.acquisition.plan), never a settings owner.
func ValidConnectorID(id string) bool { return connectorID.MatchString(id) && id != "plan" }

var modelKind = map[string]string{ModelFilm: "films", ModelSeries: "series"}

func (d ConnectorDeclaration) Validate() error {
	bad := errors.New("invalid connector declaration")
	if old, ok := historicalDeclaration(d.ID); ok {
		if d != old {
			return bad
		}
		return nil
	}
	if !ValidConnectorID(d.ID) || modelKind[d.Model] == "" || modelKind[d.Model] != d.Kind || len([]rune(d.Label)) < 1 || len([]rune(d.Label)) > 60 || !namespaceID.MatchString(d.Identifiers) || len(d.Service) > 64 || !safeSegment(d.Service) {
		return bad
	}
	return nil
}

// Validate checks a whole declaration: version, bounds, unique names, and the
// historical names kept exactly as they are.
func (c Connectors) Validate() error {
	bad := errors.New("invalid connector declarations")
	if c.Version != ConnectorsVersion || len(c.Connectors) == 0 || len(c.Connectors) > 8 {
		return bad
	}
	seen := map[string]bool{}
	for _, d := range c.Connectors {
		if seen[d.ID] || d.Validate() != nil {
			return bad
		}
		seen[d.ID] = true
	}
	return nil
}

// OnlyHistorical reports whether every declared connector is historical.
func (c Connectors) OnlyHistorical() bool {
	for _, d := range c.Connectors {
		if !HistoricalID(d.ID) {
			return false
		}
	}
	return true
}

// ConnectorModel returns the behaviour model of a connector named in a query,
// or "" when the pair is invalid. A historical connector never carries a
// model: its own is implied, so a query cannot give it another one. Any other
// connector must state its model.
func ConnectorModel(connector, model string) string {
	if d, ok := historicalDeclaration(connector); ok {
		if model != "" {
			return ""
		}
		return d.Model
	}
	if !ValidConnectorID(connector) || modelKind[model] == "" {
		return ""
	}
	return model
}
