package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	cfg "mosaune/extensionkit/acquisitionconfig"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// E3 lot 4c: the example request component of
// extension-kit/examples/acquisition-connector, built separately by
// `node scripts/project.mjs check` and signed here with a test key, declares
// the film connector "cinedemo". Neither the server nor acquisitionconfig
// names it; a loopback service speaks its own routes and JSON names.

const cinedemoKey = "cle-cinedemo-de-test"

func cinedemoComponent(t *testing.T, signer ed25519.PrivateKey) ([]byte, packageformat.Executable) {
	t.Helper()
	raw, err := os.ReadFile("../extension-kit/examples/acquisition-connector/extension.json")
	if err != nil {
		t.Fatal(err)
	}
	var m packageformat.ExecutableManifest
	if err = protocol.DecodeOne(raw, &m); err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile("../extension-kit/examples/acquisition-connector/module.wasm")
	if err != nil {
		t.Fatal("build the example component first (node scripts/project.mjs check)", err)
	}
	if signer == nil {
		raw, err = packageformat.CreateExecutable(m, code)
	} else {
		raw, err = packageformat.CreateSignedExecutable(m, code, signer)
	}
	if err != nil {
		t.Fatal(err)
	}
	p, err := packageformat.ParseExecutable(raw, version)
	if err != nil {
		t.Fatal(err)
	}
	return raw, p
}

// cinedemoService is a loopback service with the example's dialect.
type cinedemoService struct {
	mu     sync.Mutex
	calls  []string
	writes []map[string]any
	film   map[string]any
	queue  []map[string]any
}

func (s *cinedemoService) handler(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("X-Api-Key") != cinedemoKey {
		http.Error(w, "bad key", 401)
		return
	}
	call := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/demo/")
	s.calls = append(s.calls, call)
	var body map[string]any
	if r.Method != "GET" {
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad body", 400)
			return
		}
		s.writes = append(s.writes, body)
	}
	var out any
	switch {
	case !strings.HasPrefix(r.URL.Path, "/api/demo/"):
		http.Error(w, "unexpected path", 404)
		return
	case call == "GET etat":
		out = map[string]any{"logiciel": "cinedemo"}
	case call == "GET qualites":
		out = []any{map[string]any{"numero": 3, "nom": "Standard"}}
	case call == "GET dossiers":
		out = []any{map[string]any{"numero": 1, "chemin": "/films-demo"}}
	case call == "GET oeuvres" && r.URL.Query().Get("tmdb") == "42":
		out = []any{}
		if s.film != nil {
			out = []any{s.film}
		}
	case call == "GET catalogue" && r.URL.Query().Get("recherche") == "tmdb:42":
		out = []any{map[string]any{"tmdb": 42, "titre": "Test"}}
	case call == "POST oeuvres":
		body["numero"] = 7
		s.film = body
		out = body
	case call == "GET file" && r.URL.Query().Get("page") == "1" && r.URL.Query().Get("taille") == "100":
		out = map[string]any{"elements": s.queue, "total": len(s.queue)}
	default:
		http.Error(w, "unexpected "+call, 404)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *cinedemoService) snapshot() ([]string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls), len(s.writes)
}

func TestAcquisitionExampleConnectorFullPath(t *testing.T) {
	c, h, token, radarr, work, remote := setupAcquisition(t, "films")
	ctx := context.Background()
	store := cfg.ConfigurationStore{DB: c.db}
	radarrBefore, err := store.Load(ctx, "radarr")
	if err != nil {
		t.Fatal(err)
	}
	public, private, _ := ed25519.GenerateKey(nil)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: public}} }
	remoteBefore := len(remote.reads) + len(remote.writes)

	t.Run("the server and acquisitionconfig never name the connector", func(t *testing.T) {
		for _, pattern := range []string{"*.go", "../extension-kit/acquisitionconfig/*.go"} {
			files, err := filepath.Glob(pattern)
			if err != nil || len(files) == 0 {
				t.Fatal(pattern, err)
			}
			for _, name := range files {
				if strings.HasSuffix(name, "_test.go") {
					continue
				}
				data, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "cinedemo") {
					t.Fatal("connector named in", name)
				}
			}
		}
	})

	t.Run("unsigned, the component is refused", func(t *testing.T) {
		raw, p := cinedemoComponent(t, nil)
		_, revision, _ := c.recognitionPackages(ctx)
		if err := c.importRecognition(ctx, raw, p.Checksum, revision); !errors.Is(err, errUnsignedConnector) {
			t.Fatal("unsigned example accepted", err)
		}
	})

	raw, p := cinedemoComponent(t, private)

	// #27: tracking of a declared connector works from 0.0.137 only.
	t.Run("minimum core version", func(t *testing.T) {
		if p.Manifest.MinCore != "0.0.137" {
			t.Fatal("minCore", p.Manifest.MinCore)
		}
		readme, err := os.ReadFile("../extension-kit/examples/acquisition-connector/README.md")
		if err != nil || !strings.Contains(string(readme), "cœur minimal 0.0.137") {
			t.Fatal("README minimum", err)
		}
		if _, err := packageformat.ParseExecutable(raw, "0.0.136"); err == nil {
			t.Fatal("signed example accepted by core 0.0.136")
		}
		if _, err := packageformat.ParseExecutable(raw, "0.0.137"); err != nil {
			t.Fatal("signed example refused by core 0.0.137", err)
		}
	})

	installRecognitionExample(t, c, raw, p)
	chooseAcquisition(t, c, p.Manifest.Module.ID, "enable", "select")

	service := &cinedemoService{}
	server := httptest.NewServer(http.HandlerFunc(service.handler))
	t.Cleanup(server.Close)
	demo := arrConfig{ID: "cinedemo", URL: server.URL, Key: cinedemoKey, Enabled: true, Profile: 3, Root: "/films-demo", Library: radarr.Library}

	t.Run("form declared by the component", func(t *testing.T) {
		r := call(t, h, "GET", "/api/v1/acquisition/settings", token, nil)
		views := settingsIDs(t, r)
		if len(views) != 1 || views[0].ID != "cinedemo" || views[0].Kind != "films" || views[0].Label != "Cinémathèque de démonstration" || views[0].Configured {
			t.Fatal("listed connectors", views)
		}
		if views[0].Form == nil || views[0].Form.Title != "Cinémathèque de démonstration" || views[0].Form.Fields[0].Label != "Adresse de la cinémathèque" {
			t.Fatal("form of the component", views[0].Form)
		}
		if strings.Contains(r.Body.String(), radarr.URL) {
			t.Fatal("Radarr settings exposed")
		}
	})

	t.Run("connection test and settings", func(t *testing.T) {
		wrong := demo
		wrong.Key = "autre-cle-de-test"
		if r := call(t, h, "POST", "/api/v1/acquisition/test", token, c.acquisitionTestInput(t, wrong)); r.Code != 400 || strings.Contains(r.Body.String(), wrong.Key) {
			t.Fatal("wrong key accepted", r.Code, r.Body.String())
		}
		r := call(t, h, "POST", "/api/v1/acquisition/test", token, c.acquisitionTestInput(t, demo))
		if r.Code != 200 || !strings.Contains(r.Body.String(), "Standard") || !strings.Contains(r.Body.String(), "/films-demo") {
			t.Fatal("connection test", r.Code, r.Body.String())
		}
		r = call(t, h, "PUT", "/api/v1/acquisition/settings", token, c.acquisitionTestInput(t, demo))
		if r.Code != 200 || strings.Contains(r.Body.String(), cinedemoKey) {
			t.Fatal("settings", r.Code, r.Body.String())
		}
		saved, err := store.Load(ctx, "cinedemo")
		if err != nil || !saved.Enabled || saved.URL != server.URL || saved.Key != cinedemoKey || saved.Profile != 3 || saved.Root != "/films-demo" {
			t.Fatal("saved settings", saved.URL, saved.Enabled, saved.Profile, saved.Root, err)
		}
		if _, writes := service.snapshot(); writes != 0 {
			t.Fatal("configuration wrote to the service")
		}
	})

	var sent acquisitionRequest
	t.Run("preview and submission", func(t *testing.T) {
		if _, err := c.db.Exec("DELETE FROM acquisition_requests"); err != nil {
			t.Fatal(err)
		}
		r := call(t, h, "POST", "/api/v1/acquisition/preview", token, requestInput{WorkID: work, Season: -1})
		var preview requestPreview
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &preview) != nil || preview.Connector != "cinedemo" || preview.Profile != "Standard" || preview.Root != "/films-demo" || preview.Existing {
			t.Fatal("preview", r.Code, r.Body.String())
		}
		r = call(t, h, "POST", "/api/v1/acquisition/requests", token, requestInput{WorkID: work, Season: -1, Confirmation: preview.Confirmation})
		if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &sent) != nil || sent.Connector != "cinedemo" || sent.RemoteID != 7 || sent.ExternalID != 42 {
			t.Fatal("submission", r.Code, r.Body.String())
		}
		service.mu.Lock()
		defer service.mu.Unlock()
		if len(service.writes) != 1 || service.calls[len(service.calls)-1] != "POST oeuvres" {
			t.Fatal("writes", service.calls)
		}
		body := service.writes[0]
		options, _ := body["options"].(map[string]any)
		if body["qualite"] != float64(3) || body["dossier"] != "/films-demo" || body["sortie"] != "released" || body["suivi"] != true || options["chercher"] != true {
			t.Fatal("sent resource", body)
		}
		for _, name := range []string{"qualityProfileId", "rootFolderPath", "minimumAvailability", "monitored", "addOptions", "emplacement"} {
			if _, found := body[name]; found {
				t.Fatal("field outside the declared names", name, body)
			}
		}
	})

	t.Run("tracking follows the service", func(t *testing.T) {
		service.mu.Lock()
		service.queue = []map[string]any{{"oeuvre": 7, "taille": 100, "reste": 40, "alerte": "ok"}}
		service.mu.Unlock()
		c.syncRequests(testContext(ctx), videoKind, true)
		all, err := c.requests(testContext(ctx))
		if err != nil || len(all) != 1 || all[0].State != "downloading" || all[0].Progress != 60 || all[0].Message != "Copie en cours dans la cinémathèque." {
			t.Fatal("download tracking", all, err)
		}
		service.mu.Lock()
		service.queue = []map[string]any{}
		service.film["possede"] = true
		service.mu.Unlock()
		c.syncRequests(testContext(ctx), videoKind, true)
		all, err = c.requests(testContext(ctx))
		if err != nil || len(all) != 1 || all[0].State != "imported" || all[0].Imported != 1 || !strings.HasPrefix(all[0].Message, "Copié par la cinémathèque") {
			t.Fatal("import tracking", all, err)
		}
		calls, writes := service.snapshot()
		if writes != 1 || !slices.Contains(calls, "GET file") {
			t.Fatal("tracking calls", calls, writes)
		}
	})

	t.Run("factory component chosen again", func(t *testing.T) {
		calls, _ := service.snapshot()
		chooseAcquisition(t, c, "acquisition", "select")
		chooseAcquisition(t, c, p.Manifest.Module.ID, "disable", "remove")
		c.syncRequests(testContext(ctx), videoKind, true)
		all, err := c.requests(testContext(ctx))
		if err != nil || len(all) != 1 || all[0].State != "paused" {
			t.Fatal("request of the removed connector", all, err)
		}
		if now, _ := service.snapshot(); len(now) != len(calls) {
			t.Fatal("removed connector still contacted", now[len(calls):])
		}
		kept, err := store.Load(ctx, "cinedemo")
		if err != nil || kept.URL != server.URL || kept.Key != cinedemoKey {
			t.Fatal("settings of the removed connector", kept.URL, err)
		}
	})

	radarrAfter, err := store.Load(ctx, "radarr")
	if err != nil || radarrAfter.Revision != radarrBefore.Revision || radarrAfter.Key != radarrBefore.Key {
		t.Fatal("Radarr settings changed", err)
	}
	if len(remote.reads)+len(remote.writes) != remoteBefore {
		t.Fatal("Radarr contacted", remote.reads, remote.writes)
	}
}
