package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	cfg "mosaune/extensionkit/acquisitionconfig"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
	"mosaune/extensionkit/configuration"
	"mosaune/extensionkit/modules"
	"mosaune/extensionkit/registry"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// E3 lot 4b: routes and screens follow the connectors declared by the active
// request component; the administrator's explicit choice decides which one
// serves each kind. Fixtures use loopback services and synthetic keys only.

func chooseAcquisition(t *testing.T, c *catalog, id string, ops ...string) {
	t.Helper()
	for _, op := range ops {
		s, err := (registry.SQLStore{DB: c.db}).Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err = c.changeRecognition(context.Background(), id, op, s.Revision); err != nil {
			t.Fatal(op, err)
		}
	}
}

func settingsIDs(t *testing.T, r *httptest.ResponseRecorder) []acquisitionSettingsView {
	t.Helper()
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	var views []acquisitionSettingsView
	if err := json.Unmarshal(r.Body.Bytes(), &views); err != nil {
		t.Fatal(err)
	}
	return views
}

func TestAcquisitionRoutesFollowActiveDeclaration(t *testing.T) {
	c, h, token, radarr, work, remote := setupAcquisition(t, "films")
	ctx := context.Background()
	if r := confirmAcquisition(t, h, token, work, -1); r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	store := cfg.ConfigurationStore{DB: c.db}
	before, err := store.Load(ctx, "radarr")
	if err != nil || !before.Enabled {
		t.Fatal(before, err)
	}

	// Signed component declaring "exempl" (films) and Sonarr, without Radarr.
	public, private, _ := ed25519.GenerateKey(nil)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: public}} }
	_, code, err := modules.Lookup("acquisition")
	if err != nil {
		t.Fatal(err)
	}
	added := replaced(t, code, radarrDeclaration, addedDeclaration, `"radarr":`, `"exempl":`, `"connector":"radarr"`, `"connector":"exempl"`)
	raw, p := connectorComponent(t, added, connectorsCore, private)
	installRecognitionExample(t, c, raw, p)
	chooseAcquisition(t, c, p.Manifest.Module.ID, "enable", "select")
	remoteBefore := len(remote.reads) + len(remote.writes)

	t.Run("only declared connectors are listed", func(t *testing.T) {
		r := call(t, h, "GET", "/api/v1/acquisition/settings", token, nil)
		views := settingsIDs(t, r)
		if len(views) != 2 || views[0].ID != "exempl" || views[0].Label != "Exempl" || views[0].Kind != "films" || views[1].ID != "sonarr" {
			t.Fatal("listed connectors", views)
		}
		if views[0].Form == nil || views[0].Configured || views[0].URL != "" {
			t.Fatal("declared connector form missing or inherited settings", views[0])
		}
		if strings.Contains(r.Body.String(), radarr.URL) || strings.Contains(r.Body.String(), radarr.Key) {
			t.Fatal("settings of an undeclared connector exposed")
		}
	})

	t.Run("undeclared connector can be neither read nor changed", func(t *testing.T) {
		input := struct {
			arrConfig
			FormRevision string `json:"formRevision"`
		}{radarr, "any"}
		input.Enabled = false
		for _, id := range []string{"radarr", "inconnu", "plan"} {
			input.ID = id
			for _, route := range []string{"POST /api/v1/acquisition/test", "PUT /api/v1/acquisition/settings"} {
				method, path, _ := strings.Cut(route, " ")
				if r := call(t, h, method, path, token, input); r.Code != 404 || strings.Contains(r.Body.String(), radarr.URL) {
					t.Fatal(route, id, r.Code, r.Body.String())
				}
			}
			if r := call(t, h, "POST", "/api/v1/acquisition/"+id+"/pause", token, map[string]any{}); r.Code != 404 {
				t.Fatal("pause of undeclared connector", id, r.Code)
			}
		}
		after, err := store.Load(ctx, "radarr")
		if err != nil || after.Revision != before.Revision || !after.Enabled || after.Key != before.Key {
			t.Fatal("undeclared connector settings changed", after, err)
		}
	})

	t.Run("no fallback to an undeclared connector", func(t *testing.T) {
		// The administrator learns why; other accounts keep the permission refusal (accounts_test.go).
		r := call(t, h, "POST", "/api/v1/acquisition/preview", token, requestInput{WorkID: work, Season: -1})
		if r.Code != 400 || !strings.Contains(r.Body.String(), "Activez un connecteur") {
			t.Fatal("preview without an active declared connector", r.Code, r.Body.String())
		}
		c.syncRequests(testContext(ctx), videoKind, true)
		all, err := c.requests(testContext(ctx))
		if err != nil || len(all) != 1 || all[0].State != "paused" || !strings.Contains(all[0].Message, "n’est plus déclaré") {
			t.Fatal("request of an undeclared connector still followed", all, err)
		}
		if len(remote.reads)+len(remote.writes) != remoteBefore {
			t.Fatal("undeclared service contacted", remote.reads[remoteBefore:], remote.writes)
		}
	})

	// The declared connector is configured through the same routes, with its
	// own address, key and service name.
	service := &fakeArr{id: "exempl", lookup: arrObject{"tmdbId": float64(42), "title": "Test"}, queue: []arrObject{}, episodes: []arrObject{}}
	server := httptest.NewServer(http.HandlerFunc(service.handler))
	t.Cleanup(server.Close)
	exempl := arrConfig{ID: "exempl", URL: server.URL, Key: "fixture-secret", Enabled: true, Profile: 1, Root: "/new", Library: radarr.Library}

	t.Run("declared connector configured and chosen explicitly", func(t *testing.T) {
		if r := call(t, h, "PUT", "/api/v1/acquisition/settings", token, c.acquisitionTestInput(t, exempl)); r.Code != 200 {
			t.Fatal(r.Code, r.Body.String())
		}
		// A service answering with another name (here Radarr) is refused.
		wrong := exempl
		wrong.URL = radarr.URL
		if r := call(t, h, "POST", "/api/v1/acquisition/test", token, c.acquisitionTestInput(t, wrong)); r.Code != 400 || !strings.Contains(r.Body.String(), "ne correspond pas") {
			t.Fatal("service of another connector accepted", r.Code, r.Body.String())
		}
		// A new request goes to the chosen connector, never to Radarr.
		if _, err := c.db.Exec("DELETE FROM acquisition_requests"); err != nil {
			t.Fatal(err)
		}
		writes := len(remote.writes)
		r := confirmAcquisition(t, h, token, work, -1)
		if r.Code != 201 {
			t.Fatal(r.Code, r.Body.String())
		}
		var sent acquisitionRequest
		_ = json.Unmarshal(r.Body.Bytes(), &sent)
		if sent.Connector != "exempl" || sent.Endpoint != "" && sent.Endpoint != server.URL || len(service.writes) != 1 || service.writes[0] != "POST movie" || len(remote.writes) != writes {
			t.Fatal("request not sent to the chosen connector", sent, service.writes, remote.writes)
		}
	})

	t.Run("signature checked again at run time", func(t *testing.T) {
		other, _, _ := ed25519.GenerateKey(nil)
		c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "autre", Key: other}} }
		defer func() { c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: public}} } }()
		if r := call(t, h, "GET", "/api/v1/acquisition/settings", token, nil); r.Code != 409 || !strings.Contains(r.Body.String(), "pas signé") {
			t.Fatal("component no longer trusted still served", r.Code, r.Body.String())
		}
	})

	t.Run("explicit choice kept when the component changes", func(t *testing.T) {
		chooseAcquisition(t, c, "acquisition", "select")
		views := settingsIDs(t, call(t, h, "GET", "/api/v1/acquisition/settings", token, nil))
		if len(views) != 2 || views[0].ID != "radarr" || views[1].ID != "sonarr" {
			t.Fatal("factory component connectors", views)
		}
		after, err := store.Load(ctx, "radarr")
		if err != nil || after.Revision != before.Revision || !after.Enabled {
			t.Fatal("Radarr settings changed", after, err)
		}
		kept, err := store.Load(ctx, "exempl")
		if err != nil || !kept.Enabled || kept.URL != server.URL {
			t.Fatal("undeclared connector settings lost", kept, err)
		}
	})
}

// A connector enabled by an earlier choice and declared again must not leave
// two connectors serving one kind: the host refuses both until one is paused.
func TestAcquisitionOneActiveConnectorPerKind(t *testing.T) {
	c, h, token, radarr, work, remote := setupAcquisition(t, "films")
	ctx := context.Background()
	store := cfg.ConfigurationStore{DB: c.db}
	if err := store.Register(ctx, "exempl"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, cfg.Configuration{ID: "exempl", URL: "http://exempl.invalid", Key: "cle-exempl-de-test", Enabled: true, Profile: 1, Root: "/films", Library: radarr.Library}); err != nil {
		t.Fatal(err)
	}
	// A session whose component declares two film connectors.
	desc, code, err := modules.Lookup("acquisition")
	if err != nil {
		t.Fatal(err)
	}
	declared := []a.ConnectorDeclaration{historicalConnector("radarr"), {ID: "exempl", Label: "Exempl", Kind: "films", Model: a.ModelFilm, Identifiers: "tmdb", Service: "exempl"}, historicalConnector("sonarr")}
	session := context.WithValue(context.Background(), acquisitionSessionKey{}, &acquisitionSession{owner: c, descriptor: desc, code: code, checksum: desc.ID + ":" + recognitionHash(code), connectors: declared})
	with := func(method, path string, body any) *httptest.ResponseRecorder {
		data, _ := json.Marshal(body)
		r := httptest.NewRequestWithContext(session, method, "http://127.0.0.1"+path, strings.NewReader(string(data)))
		r.Header.Set("X-Mosaune-Token", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	remoteBefore := len(remote.reads) + len(remote.writes)
	if r := with("POST", "/api/v1/acquisition/preview", requestInput{WorkID: work, Season: -1}); r.Code != 400 || !strings.Contains(r.Body.String(), "Plusieurs connecteurs") {
		t.Fatal("two active connectors for one kind", r.Code, r.Body.String())
	}
	if len(remote.reads)+len(remote.writes) != remoteBefore {
		t.Fatal("a service was contacted while the choice is ambiguous")
	}
	old, _ := store.Load(ctx, "radarr")
	if r := with("PUT", "/api/v1/acquisition/settings", c.acquisitionTestInput(t, radarr)); r.Code != 409 || !strings.Contains(r.Body.String(), "Exempl") {
		t.Fatal("second active connector accepted", r.Code, r.Body.String())
	}
	if now, _ := store.Load(ctx, "radarr"); now.Revision != old.Revision {
		t.Fatal("refused activation changed settings")
	}
	if r := with("POST", "/api/v1/acquisition/exempl/pause", map[string]any{}); r.Code != 204 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := with("PUT", "/api/v1/acquisition/settings", c.acquisitionTestInput(t, radarr)); r.Code != 200 {
		t.Fatal("activation after pause", r.Code, r.Body.String())
	}
	if r := with("POST", "/api/v1/acquisition/preview", requestInput{WorkID: work, Season: -1}); r.Code != 200 {
		t.Fatal("preview with one active connector", r.Code, r.Body.String())
	}
	if v, _ := store.Load(ctx, "exempl"); v.Enabled || v.Key != "cle-exempl-de-test" {
		t.Fatal("paused connector settings", v)
	}
}

// Retiring the last request component removes the settings of declared
// connectors as well as Radarr's and Sonarr's, never the component's own.
func TestAcquisitionRetirementRemovesDeclaredConnectors(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	store := cfg.ConfigurationStore{DB: c.db}
	for _, id := range []string{"radarr", "exempl"} {
		if err := store.Register(ctx, id); err != nil {
			t.Fatal(err)
		}
		if err := store.Save(ctx, cfg.Configuration{ID: id, URL: "http://" + id + ".invalid", Key: "cle-" + id, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	kept := []string{"mosaune.acquisition.plan", "mosaune.acquisition.plan.extra", "mosaune.tmdb-search"}
	for _, owner := range kept {
		if err := (configuration.SQLStore{DB: c.db}).Register(ctx, owner, configSchema()); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = (cfg.ConfigurationStore{DB: tx}).Reconcile(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"radarr", "exempl"} {
		if v, err := store.Load(ctx, id); err != nil || v.Key != "" || v.URL != "" {
			t.Fatal("retired connector settings remain", id, v, err)
		}
	}
	for _, owner := range kept {
		var n int
		if err = c.db.QueryRow("SELECT count(*) FROM extension_configuration WHERE owner=?", owner).Scan(&n); err != nil || n != 1 {
			t.Fatal("unrelated settings removed", owner, n, err)
		}
	}
}
