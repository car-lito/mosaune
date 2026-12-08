package acquisition

import (
	"encoding/json"
	"os"
	"testing"
)

func declared(list ...ConnectorDeclaration) Connectors {
	return Connectors{Version: ConnectorsVersion, Connectors: list}
}

var example = ConnectorDeclaration{ID: "exemple", Label: "Service d’exemple", Kind: "films", Model: ModelFilm, Identifiers: "tmdb", Service: "exemple"}

func TestConnectorDeclarations(t *testing.T) {
	if err := declared(Historical()...).Validate(); err != nil || !declared(Historical()...).OnlyHistorical() {
		t.Fatal("historical list must stay valid and historical", err)
	}
	if err := declared(append(Historical(), example)...).Validate(); err != nil || declared(example).OnlyHistorical() {
		t.Fatal("a new film connector is a valid, non-historical declaration", err)
	}
	// A historical name keeps its exact meaning, for every component.
	radarr := Historical()[0]
	for name, change := range map[string]func(*ConnectorDeclaration){
		"kind":        func(d *ConnectorDeclaration) { d.Kind, d.Model = "series", ModelSeries },
		"label":       func(d *ConnectorDeclaration) { d.Label = "Autre" },
		"identifiers": func(d *ConnectorDeclaration) { d.Identifiers = "imdb" },
		"service":     func(d *ConnectorDeclaration) { d.Service = "autre" },
	} {
		d := radarr
		change(&d)
		if declared(d).Validate() == nil {
			t.Fatal("historical name redeclared with another", name)
		}
	}
	for name, d := range map[string]ConnectorDeclaration{
		"reserved":   {ID: "plan", Label: "X", Kind: "films", Model: ModelFilm, Identifiers: "tmdb", Service: "x"},
		"uppercase":  {ID: "Exemple", Label: "X", Kind: "films", Model: ModelFilm, Identifiers: "tmdb", Service: "x"},
		"short":      {ID: "x", Label: "X", Kind: "films", Model: ModelFilm, Identifiers: "tmdb", Service: "x"},
		"model":      {ID: "exemple", Label: "X", Kind: "films", Model: "music", Identifiers: "tmdb", Service: "x"},
		"kind":       {ID: "exemple", Label: "X", Kind: "series", Model: ModelFilm, Identifiers: "tmdb", Service: "x"},
		"label":      {ID: "exemple", Label: "", Kind: "films", Model: ModelFilm, Identifiers: "tmdb", Service: "x"},
		"namespace":  {ID: "exemple", Label: "X", Kind: "films", Model: ModelFilm, Identifiers: "TMDB", Service: "x"},
		"service":    {ID: "exemple", Label: "X", Kind: "films", Model: ModelFilm, Identifiers: "tmdb", Service: "a/b"},
		"no service": {ID: "exemple", Label: "X", Kind: "films", Model: ModelFilm, Identifiers: "tmdb"},
	} {
		if declared(d).Validate() == nil {
			t.Fatal("invalid declaration accepted:", name)
		}
	}
	if declared(example, example).Validate() == nil || declared().Validate() == nil || (Connectors{Version: 2, Connectors: Historical()}).Validate() == nil {
		t.Fatal("duplicate, empty or unknown version accepted")
	}
	many := []ConnectorDeclaration{}
	for _, id := range []string{"aa", "ab", "ac", "ad", "ae", "af", "ag", "ah", "ai"} {
		d := example
		d.ID = id
		many = append(many, d)
	}
	if declared(many...).Validate() == nil {
		t.Fatal("more than eight connectors accepted")
	}
}

func TestConnectorModel(t *testing.T) {
	for _, c := range []struct{ connector, model, want string }{
		{"radarr", "", ModelFilm}, {"sonarr", "", ModelSeries},
		// A query cannot give a historical connector another behaviour.
		{"radarr", ModelSeries, ""}, {"radarr", ModelFilm, ""},
		{"exemple", "", ""}, {"exemple", ModelFilm, ModelFilm}, {"exemple", ModelSeries, ModelSeries},
		{"exemple", "music", ""}, {"plan", ModelFilm, ""},
	} {
		if got := ConnectorModel(c.connector, c.model); got != c.want {
			t.Fatalf("%s/%s: %q, want %q", c.connector, c.model, got, c.want)
		}
	}
}

// Behaviour checks follow the declared model, not the name.
func TestDeclaredConnectorFollowsItsModel(t *testing.T) {
	film := Query{Connector: "exemple", Model: ModelFilm, Season: -1}
	if film.Validate() != nil || (Query{Connector: "exemple", Season: -1}).Validate() == nil {
		t.Fatal("declared connector needs its model in the query")
	}
	if (Query{Connector: "exemple", Model: ModelFilm, Season: 1, Seasons: []int{1}}).Validate() == nil {
		t.Fatal("film model accepted a season")
	}
	plan := Plan{Write: "create", MinimumAvailability: "released", Seasons: []int{}}
	if plan.Validate(film) != nil {
		t.Fatal("film plan refused for a declared film connector")
	}
	var transports map[string]Transport
	var formats map[string]WireFormat
	for file, target := range map[string]any{"../../../modules/acquisition/source/transport.json": &transports, "../../../modules/acquisition/source/wire.json": &formats} {
		raw, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(raw, target) != nil {
			t.Fatal("fixture", file, err)
		}
	}
	filmQuery, seriesQuery := TransportQuery{Connector: "exemple", Model: ModelFilm}, TransportQuery{Connector: "exemple", Model: ModelSeries}
	if transports["radarr"].ValidateFor(filmQuery) != nil || transports["radarr"].ValidateFor(seriesQuery) == nil || transports["sonarr"].ValidateFor(seriesQuery) != nil {
		t.Fatal("transport not checked by model")
	}
	if transports["radarr"].ValidateFor(TransportQuery{Connector: "radarr", Model: ModelFilm}) == nil || transports["radarr"].Validate("exemple") == nil {
		t.Fatal("historical connector given a model, or declared connector without model, accepted")
	}
	if formats["radarr"].ValidateFor(filmQuery) != nil || formats["sonarr"].ValidateFor(filmQuery) == nil {
		t.Fatal("JSON format not checked by model")
	}
	if (Tracking{Connector: "exemple", Model: ModelFilm, Season: -1}).Validate() != nil || (Tracking{Connector: "exemple", Season: -1}).Validate() == nil {
		t.Fatal("tracking not checked by model")
	}
	if (ObservationPlan{Version: 1}).Validate(ObservationQuery{Connector: "exemple", Model: ModelSeries}) != nil || (ObservationPlan{Version: 1}).Validate(ObservationQuery{Connector: "exemple"}) == nil {
		t.Fatal("observation plan not checked by model")
	}
}
