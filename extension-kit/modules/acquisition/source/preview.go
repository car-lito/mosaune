package main

import (
	_ "embed"
	"encoding/json"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
)

//go:embed preview.json
var previewJSON []byte

func previewPlan(q a.PreviewQuery) (a.PreviewPlan, error) {
	var plans map[string]a.PreviewPlan
	if err := json.Unmarshal(previewJSON, &plans); err != nil {
		return a.PreviewPlan{}, err
	}
	// The reads depend on the kind. A declared connector named by the host
	// (core 0.0.135) is prepared under its own name; a historical one keeps
	// the connector of preview.json.
	p := plans[q.Kind]
	if q.Connector != "" {
		p.Connector = q.Connector
	}
	return p, p.Validate(q)
}
