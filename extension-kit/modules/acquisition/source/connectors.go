package main

import (
	_ "embed"
	"encoding/json"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
)

//go:embed connectors.json
var connectorsJSON []byte

// connectors declares the services this component can reach (core 0.0.134).
// The provided component keeps the historical Radarr and Sonarr exactly. The
// host alone validates declarations: it never relies on a component's own check.
func connectors() (a.Connectors, error) {
	var list a.Connectors
	err := json.Unmarshal(connectorsJSON, &list)
	return list, err
}
