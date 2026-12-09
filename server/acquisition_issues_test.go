package main

import (
	"context"
	"encoding/json"
	cfg "mosaune/extensionkit/acquisitionconfig"
	"mosaune/extensionkit/registry"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// #25: the permission is checked on the destination actually used, and the
// preview, the confirmation and the submission use that same snapshot.
func TestAcquisitionDestinationCheckedWhereUsed(t *testing.T) {
	c, _, _, radarr, work, remote := setupAcquisition(t, "films")
	ctx := testContext(context.Background())
	mods, _ := enabledModules("video,music")
	h := newHandler(fstest.MapFS{"index.html": {Data: []byte("ui")}}, mods, c)
	owner, err := c.account(context.Background(), "test-user")
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err = c.issueSession(w, httptest.NewRequest("GET", "http://127.0.0.1", nil), owner); err != nil {
		t.Fatal(err)
	}
	var session struct{ Token string }
	_ = json.Unmarshal(w.Body.Bytes(), &session)
	admin := &accountClient{t: t, h: h, cookie: w.Result().Cookies()[0], token: session.Token}
	admin.create("Requester", accountTestPassword, map[string]libraryGrant{radarr.Library: {View: true, Request: true}})
	requester := &accountClient{t: t, h: h}
	requester.enter("login", map[string]string{"name": "Requester", "password": accountTestPassword})

	other, err := c.scan(ctx, library{Name: "Films reserves", Kind: "films", Path: t.TempDir()}, true)
	if err != nil {
		t.Fatal(err)
	}
	var allowedName string
	if err = c.db.QueryRow(`SELECT name FROM libraries WHERE id=?`, radarr.Library).Scan(&allowedName); err != nil {
		t.Fatal(err)
	}
	store := cfg.ConfigurationStore{DB: c.db}
	snapshot, err := c.arrConfig(ctx, "radarr")
	if err != nil {
		t.Fatal(err)
	}
	// An administrative change completes: Radarr now delivers to a folder the
	// requester cannot use.
	moved, _ := store.Load(ctx, "radarr")
	moved.Library = other.ID
	if err = store.Save(ctx, moved); err != nil {
		t.Fatal(err)
	}
	remote.mu.Lock()
	contacted := len(remote.reads) + len(remote.writes)
	remote.mu.Unlock()

	t.Run("refused on the folder now used, before any service call", func(t *testing.T) {
		for _, path := range []string{"/api/v1/acquisition/preview", "/api/v1/acquisition/requests"} {
			r := requester.request("POST", path, map[string]any{"workId": work, "season": -1, "confirmation": "x"})
			if r.Code != 403 || strings.Contains(r.Body.String(), other.Name) || strings.Contains(r.Body.String(), other.Path) || strings.Contains(r.Body.String(), "Radarr") {
				t.Fatal(path, r.Code, r.Body.String())
			}
		}
		remote.mu.Lock()
		defer remote.mu.Unlock()
		if len(remote.reads)+len(remote.writes) != contacted {
			t.Fatal("service contacted for a refused destination")
		}
	})

	t.Run("one snapshot from authorization to preview", func(t *testing.T) {
		sctx, done, err := (arrClient{arrConfig{owner: c}}).openSession(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		item, err := c.work(sctx, work)
		if err != nil {
			t.Fatal(err)
		}
		// The caller authorized the snapshot read before the change: the
		// preview describes that destination, never the one stored since.
		p, used, _, _, err := c.previewRequest(sctx, requestInput{WorkID: work, Season: -1}, item, historicalConnector("radarr"), snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if p.Library != allowedName || used.Library != radarr.Library {
			t.Fatal("preview used another destination than the authorized one", p.Library, used.Library)
		}
		// Its confirmation cannot carry the request to the new destination.
		r := requester.request("POST", "/api/v1/acquisition/requests", map[string]any{"workId": work, "season": -1, "confirmation": p.Confirmation})
		if r.Code != 403 {
			t.Fatal("confirmation reused for another destination", r.Code, r.Body.String())
		}
		remote.mu.Lock()
		defer remote.mu.Unlock()
		for _, write := range remote.writes {
			if strings.HasPrefix(write, "POST movie") {
				t.Fatal("request submitted", remote.writes)
			}
		}
	})
}

// #26: with the request component disabled, tracking is paused before any
// connector setting is read or any service called; it resumes after the
// component is enabled again, without a second submission.
func TestAcquisitionTrackingPausedWhileComponentDisabled(t *testing.T) {
	c, h, token, _, work, remote := setupAcquisition(t, "films")
	ctx := testContext(context.Background())
	if r := confirmAcquisition(t, h, token, work, -1); r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	request := func() acquisitionRequest {
		t.Helper()
		all, err := c.requests(ctx)
		if err != nil || len(all) != 1 {
			t.Fatal(all, err)
		}
		return all[0]
	}
	calls := func() (int, int) {
		remote.mu.Lock()
		defer remote.mu.Unlock()
		return len(remote.reads), len(remote.writes)
	}
	change := func(op string) {
		t.Helper()
		s, _ := (registry.SQLStore{DB: c.db}).Load(context.Background())
		if err := c.changeRecognition(context.Background(), "acquisition", op, s.Revision); err != nil {
			t.Fatal(op, err)
		}
	}
	sent := request()
	_, writes := calls()

	// An interrupted cycle is not a deactivation: nothing changes.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	c.syncRequests(cancelled, videoKind, true)
	if v := request(); v.State != sent.State || v.Message != sent.Message || v.Updated != sent.Updated {
		t.Fatal("cancelled cycle changed the request", v)
	}

	change("disable")
	// Settings that cannot be read do not matter: they are not read.
	var stored string
	if err := c.db.QueryRow(`SELECT values_json FROM extension_configuration WHERE owner='mosaune.acquisition.radarr'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Exec(`UPDATE extension_configuration SET values_json='{"url":1}' WHERE owner='mosaune.acquisition.radarr'`); err != nil {
		t.Fatal(err)
	}
	reads, _ := calls()
	c.syncRequests(ctx, videoKind, true)
	paused := request()
	if paused.State != "paused" || !strings.Contains(paused.Message, "composant de demandes est désactivé") || paused.ExternalID != sent.ExternalID || paused.RemoteID != sent.RemoteID {
		t.Fatal("request not paused while the component is disabled", paused)
	}
	if r, w := calls(); r != reads || w != writes {
		t.Fatal("service contacted while the component is disabled")
	}
	if _, err := c.db.Exec(`UPDATE extension_configuration SET values_json=? WHERE owner='mosaune.acquisition.radarr'`, stored); err != nil {
		t.Fatal(err)
	}

	change("enable")
	c.syncRequests(ctx, videoKind, true)
	resumed := request()
	if resumed.State == "paused" || resumed.State == "unreachable" || resumed.ID != sent.ID {
		t.Fatal("tracking did not resume", resumed)
	}
	if r, w := calls(); r == reads || w != writes {
		t.Fatal("tracking not resumed or request sent again", r, w)
	}
	if r := call(t, h, "POST", "/api/v1/acquisition/requests", token, requestInput{WorkID: work, Season: -1}); r.Code != 200 {
		t.Fatal("existing request not returned", r.Code)
	}
	if _, w := calls(); w != writes {
		t.Fatal("request sent a second time")
	}
}
