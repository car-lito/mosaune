package main

import (
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestApplicationAddressesServeTheShell(t *testing.T) {
	modules, _ := enabledModules("video,music")
	c, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	ui := fstest.MapFS{
		"index.html":         {Data: []byte("shell")},
		"assets/index-a1.js": {Data: []byte("script")},
		"tmdb-logo.svg":      {Data: []byte("<svg/>")},
	}
	handler := newHandler(ui, modules, c)
	for _, tc := range []struct {
		method, path string
		want         int
		body         string
	}{
		{"GET", "/", 200, "shell"},
		{"GET", "/films", 200, "shell"},
		{"GET", "/fiche/K7Q2X", 200, "shell"},
		{"GET", "/oeuvre/a1b2", 200, "shell"},
		{"GET", "/personne/tmdb/287", 200, "shell"},
		{"GET", "/artiste?nom=M.%20Nom", 200, "shell"},
		{"GET", "/reglages/metadonnees", 200, "shell"},
		{"GET", "/reglages/extensions/paquets/atelier.ambre", 200, "shell"},
		{"GET", "/adresse/inconnue", 200, "shell"},
		{"HEAD", "/films", 200, ""},
		{"GET", "/assets/index-a1.js", 200, "script"},
		{"GET", "/tmdb-logo.svg", 200, "<svg/>"},
		// Missing files and API routes never become the application page.
		{"GET", "/assets/missing.js", 404, ""},
		{"GET", "/assets/", 404, ""},
		{"GET", "/favicon.ico", 404, ""},
		{"GET", "/api", 307, ""}, // ServeMux redirects to /api/, which stays an API 404
		{"GET", "/api/v1/unknown", 401, ""},
		{"GET", "/healthz", 200, ""},
		{"POST", "/films", 405, ""},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, "http://127.0.0.1"+tc.path, nil))
		if w.Code != tc.want || tc.body != "" && w.Body.String() != tc.body {
			t.Errorf("%s %s: %d %q", tc.method, tc.path, w.Code, w.Body.String())
		}
		if tc.body == "shell" && w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("%s: type %q", tc.path, w.Header().Get("Content-Type"))
		}
	}
}
