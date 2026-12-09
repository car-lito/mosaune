// Example request component (E3 lot 4c). It declares one film connector,
// "cinedemo", that neither the server nor acquisitionconfig names: its routes,
// JSON names, form and tracking messages come from this component alone. The
// host keeps the address, the key, the authentication header and every bound.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/sdk"
	"os"
)

var (
	//go:embed connectors.json
	connectorsJSON []byte
	//go:embed settings.json
	settingsJSON []byte
	//go:embed transport.json
	transportJSON []byte
	//go:embed wire.json
	wireJSON []byte
)

var errUnknown = errors.New("connecteur non déclaré par ce composant")

func connectors() (a.Connectors, error) {
	var list a.Connectors
	if err := json.Unmarshal(connectorsJSON, &list); err != nil {
		return list, err
	}
	return list, list.Validate()
}

// declared accepts only a connector of this component, named with its model.
func declared(connector, model string) error {
	list, err := connectors()
	if err != nil {
		return err
	}
	for _, d := range list.Connectors {
		if d.ID == connector && d.Model == model {
			return nil
		}
	}
	return errUnknown
}

func settings(q a.TransportQuery) (a.Settings, error) {
	var form a.Settings
	if err := declared(q.Connector, q.Model); err != nil {
		return form, err
	}
	if err := json.Unmarshal(settingsJSON, &form); err != nil {
		return form, err
	}
	return form, form.Validate()
}

func transport(q a.TransportQuery) (a.Transport, error) {
	var p a.Transport
	if err := declared(q.Connector, q.Model); err != nil {
		return p, err
	}
	if err := json.Unmarshal(transportJSON, &p); err != nil {
		return p, err
	}
	return p, p.ValidateFor(q)
}

func wire(q a.TransportQuery) (a.WireFormat, error) {
	var f a.WireFormat
	if err := declared(q.Connector, q.Model); err != nil {
		return f, err
	}
	if err := json.Unmarshal(wireJSON, &f); err != nil {
		return f, err
	}
	return f, f.ValidateFor(q)
}

func observations(q a.ObservationQuery) (a.ObservationPlan, error) {
	p := a.ObservationPlan{Version: 1, Reads: []a.ObservationRead{}}
	if err := declared(q.Connector, q.Model); err != nil {
		return p, err
	}
	if q.RemoteID != 0 {
		p.Reads = append(p.Reads, a.ObservationRead{Operation: "queue", Limit: 5})
	}
	return p, p.Validate(q)
}

func preparation(q a.PreviewQuery) (a.PreviewPlan, error) {
	p := a.PreviewPlan{Version: 1, Connector: q.Connector, Reads: []string{"status", "profiles", "roots", "find"}, Missing: "lookup",
		MissingMessage: "Ce film est absent du catalogue de la cinémathèque.", SeasonMessage: "Saison absente de la cinémathèque.", ProfilePrefix: "Qualité #"}
	if err := declared(q.Connector, q.Model); err != nil {
		return p, err
	}
	return p, p.Validate(q)
}

// Imports and local availability are checked for every media kind at
// installation, whatever the declared connectors: both stay verified.
func importPlan(q a.PreviewQuery) (a.ImportPlan, error) {
	p := a.ImportPlan{Version: 1, Mode: "verified", Limit: 5000, Reads: []string{}}
	if q.Kind == "series" {
		p.Reads = append(p.Reads, "episodefiles")
	}
	return p, p.Validate(q)
}

func matchImports(q a.ImportQuery) (a.ImportResult, error) {
	out := a.ImportResult{Slots: []int{}}
	p, err := importPlan(q.Scope)
	if err != nil || q.Validate() != nil {
		return out, errors.New("candidats invalides")
	}
	for _, c := range q.Candidates {
		if q.Scope.Kind == "films" || q.Scope.Season < 0 || q.Scope.Season == c.Season {
			out.Slots = append(out.Slots, c.Slot)
		}
	}
	return out, out.Validate(q, p)
}

func availability(q a.AvailabilityQuery) (a.AvailabilityResult, error) {
	out, err := q.Eligible()
	if err != nil {
		return out, err
	}
	return out, out.Validate(q)
}

// plan: a new film is created and searched at once; a known film without a
// file is searched again; a film already present is left as it is.
func plan(q a.Query) (a.Plan, error) {
	p := a.Plan{Write: "update", Seasons: []int{}}
	if err := declared(q.Connector, q.Model); err != nil {
		return p, err
	}
	switch {
	case q.RemoteID == 0:
		p.Write, p.MinimumAvailability, p.SearchOnAdd = "create", "released", true
	case q.HasFile:
		p.Write = "none"
	default:
		p.Search = "movie"
	}
	return p, p.Validate(q)
}

func workflow(q a.Query) (a.Workflow, error) {
	p, err := plan(q)
	if err != nil {
		return a.Workflow{}, err
	}
	w := a.Workflow{Version: 1, Plan: p, Actions: []a.Action{}}
	if p.Write == "none" {
		return w, w.Validate(q)
	}
	fields := map[string]a.Value{"monitored": a.Constant(true)}
	write := a.Action{Operation: p.Write, Fields: fields}
	if p.Write == "create" {
		fields["qualityProfileId"] = a.Reference("destination.profile")
		fields["rootFolderPath"] = a.Reference("destination.root")
		fields["minimumAvailability"] = a.Constant(p.MinimumAvailability)
		fields["addOptions"] = a.Constant(map[string]any{"searchForMovie": p.SearchOnAdd})
		write.Drop = []string{"path"}
	}
	w.Actions = append(w.Actions, write)
	if p.Search != "" {
		w.Actions = append(w.Actions, a.Action{Operation: "search", Fields: map[string]a.Value{"name": a.Constant(p.Search), "movieIds": a.Reference("resource.ids")}})
	}
	return w, w.Validate(q)
}

func track(q a.Tracking) (a.TrackingResult, error) {
	total, imported := q.Counts()
	r := a.TrackingResult{Total: total, Imported: imported, State: "waiting", Message: "La cinémathèque attend une copie de ce film."}
	if err := declared(q.Connector, q.Model); err != nil {
		return r, err
	}
	if q.RemoteID == 0 {
		r.State, r.Message = "missing", "Absent de la cinémathèque. Mosaune ne renvoie pas la demande automatiquement."
		return r, r.Validate(q)
	}
	if !q.Monitored {
		r.State, r.Message = "unmonitored", "La cinémathèque ne surveille plus ce film."
	}
	if q.Uncertain {
		r.State, r.Message = "uncertain", "Envoi non confirmé : vérifiez le film dans la cinémathèque avant de relancer."
	}
	var size, left float64
	queued, blocked := false, false
	for _, row := range q.Queue {
		if row.RemoteID != q.RemoteID {
			continue
		}
		queued = true
		size += row.Size
		left += row.Remaining
		blocked = blocked || row.Status == "warning" || row.Status == "error"
	}
	if size > 0 {
		r.Progress = max(0, min(100, (size-left)*100/size))
	}
	if queued {
		r.State, r.Message = "downloading", "Copie en cours dans la cinémathèque."
		if blocked {
			r.State, r.Message = "blocked", "La cinémathèque signale un blocage."
		}
	}
	if q.Local > 0 {
		r.State, r.Message = "available", "Disponible dans votre bibliothèque."
	} else if imported > 0 && !queued {
		r.State, r.Message = "imported", "Copié par la cinémathèque, pas encore identifié dans Mosaune."
	}
	return r, r.Validate(q)
}

func main() {
	if err := sdk.ServeSized(os.Stdin, os.Stdout, 1<<20, handle); err != nil {
		os.Exit(1)
	}
}

func decoded[Q any, R any](payload json.RawMessage, run func(Q) (R, error)) (any, *protocol.Failure) {
	var q Q
	if protocol.DecodeOne(payload, &q) != nil {
		return nil, failure
	}
	out, err := run(q)
	if err != nil {
		return nil, failure
	}
	return out, nil
}

var failure = &protocol.Failure{Code: "invalid_acquisition_plan", Message: "Demande incompatible avec la cinémathèque de démonstration."}

func handle(r protocol.Request) (any, *protocol.Failure) {
	if r.Capability != a.Capability {
		return nil, failure
	}
	switch r.Operation {
	case "describe-connectors":
		return decoded(r.Payload, func(struct{}) (a.Connectors, error) { return connectors() })
	case "describe", "tracking-info", "workflow-info":
		return decoded(r.Payload, func(struct{}) (struct{ Version int }, error) { return struct{ Version int }{1}, nil })
	case "describe-settings":
		return decoded(r.Payload, settings)
	case "describe-transport":
		return decoded(r.Payload, transport)
	case "describe-wire":
		return decoded(r.Payload, wire)
	case "observation-plan":
		return decoded(r.Payload, observations)
	case "preparation-plan":
		return decoded(r.Payload, preparation)
	case "import-plan":
		return decoded(r.Payload, importPlan)
	case "match-imports":
		return decoded(r.Payload, matchImports)
	case "local-availability":
		return decoded(r.Payload, availability)
	case "plan":
		return decoded(r.Payload, plan)
	case "submission-workflow":
		return decoded(r.Payload, workflow)
	case "track":
		return decoded(r.Payload, track)
	}
	return nil, failure
}
