package main

import (
	a "mosaune/extensionkit/capabilities/acquisition/v1"
	"testing"
)

func TestExampleDeclaresOnlyItsConnector(t *testing.T) {
	list, err := connectors()
	if err != nil || len(list.Connectors) != 1 || list.OnlyHistorical() {
		t.Fatal("declaration", list, err)
	}
	q := a.TransportQuery{Connector: "cinedemo", Model: a.ModelFilm}
	if _, err := settings(q); err != nil {
		t.Fatal("settings", err)
	}
	if _, err := transport(q); err != nil {
		t.Fatal("transport", err)
	}
	if _, err := wire(q); err != nil {
		t.Fatal("wire", err)
	}
	for _, other := range []a.TransportQuery{{Connector: "radarr"}, {Connector: "cinedemo", Model: a.ModelSeries}, {Connector: "autre", Model: a.ModelFilm}} {
		if _, err := transport(other); err == nil {
			t.Fatal("undeclared connector served", other)
		}
	}
}

func TestExampleFilmWorkflowAndTracking(t *testing.T) {
	fresh := a.Query{Connector: "cinedemo", Model: a.ModelFilm, Season: -1}
	w, err := workflow(fresh)
	if err != nil || len(w.Actions) != 1 || w.Actions[0].Operation != "create" {
		t.Fatal("new film", w, err)
	}
	known := fresh
	known.RemoteID = 7
	if w, err = workflow(known); err != nil || len(w.Actions) != 2 || w.Actions[1].Operation != "search" {
		t.Fatal("known film without file", w, err)
	}
	known.HasFile = true
	if w, err = workflow(known); err != nil || len(w.Actions) != 0 {
		t.Fatal("film already present", w, err)
	}
	q := a.Tracking{Connector: "cinedemo", Model: a.ModelFilm, RemoteID: 7, Season: -1, Monitored: true, Queue: []a.QueueItem{{RemoteID: 7, Size: 100, Remaining: 25}}}
	r, err := track(q)
	if err != nil || r.State != "downloading" || r.Progress != 75 {
		t.Fatal("download", r, err)
	}
	q.Queue, q.HasFile = nil, true
	if r, err = track(q); err != nil || r.State != "imported" {
		t.Fatal("imported", r, err)
	}
}

func TestExampleAnswersInstallationChecks(t *testing.T) {
	for _, kind := range []string{"films", "series"} {
		season := -1
		if kind == "series" {
			season = 1
		}
		if _, err := importPlan(a.PreviewQuery{Kind: kind, Season: season}); err != nil {
			t.Fatal("imports", kind, err)
		}
		if _, err := availability(a.AvailabilityQuery{Scope: a.PreviewQuery{Kind: kind, Season: -1}}); err != nil {
			t.Fatal("availability", kind, err)
		}
	}
	if _, err := preparation(a.PreviewQuery{Kind: "films", Season: -1, Connector: "cinedemo", Model: a.ModelFilm}); err != nil {
		t.Fatal("preview", err)
	}
	if _, err := preparation(a.PreviewQuery{Kind: "films", Season: -1}); err == nil {
		t.Fatal("preview of a historical connector accepted")
	}
	for _, id := range []int{0, 7} {
		if _, err := observations(a.ObservationQuery{Connector: "cinedemo", Model: a.ModelFilm, RemoteID: id}); err != nil {
			t.Fatal("observations", id, err)
		}
	}
}
