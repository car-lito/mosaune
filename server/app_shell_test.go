package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

// A link followed from another site opens an application page, and only that:
// every API route, file, media stream, fetch, iframe, mutation, wrong host or
// wrong origin keeps the cross-site refusal (ADDRESSES.md).
func TestCrossSiteLinksOpenOnlyApplicationPages(t *testing.T) {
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
	type request struct {
		method, host, path, site, mode, dest, origin string
		want                                         int
	}
	page := func(path string) request {
		return request{"GET", "127.0.0.1", path, "cross-site", "navigate", "document", "", 200}
	}
	refused := func(r request) request { r.want = 403; return r }
	cases := []request{
		page("/"), page("/films"), page("/fiche/K7Q2X"), page("/oeuvre/a1b2"), page("/personne/tmdb/287"),
		page("/artiste?nom=M.%20Nom"), page("/reglages/extensions/fournisseurs/tmdb"), page("/adresse/inconnue"),
		{"GET", "127.0.0.1", "/films", "same-site", "navigate", "document", "", 200},
		// Not an application page.
		refused(page("/api/v1/status")), refused(page("/api/v1/library")), refused(page("/api/v1/media/abc/stream")),
		refused(page("/api/v1/unknown")), refused(page("/api")), refused(page("/healthz")),
		refused(page("/assets/index-a1.js")), refused(page("/tmdb-logo.svg")), refused(page("/assets/missing.js")), refused(page("/favicon.ico")),
		// Not a top-level document navigation.
		{"GET", "127.0.0.1", "/films", "cross-site", "cors", "empty", "", 403},
		{"GET", "127.0.0.1", "/films", "cross-site", "no-cors", "script", "", 403},
		{"GET", "127.0.0.1", "/films", "cross-site", "navigate", "iframe", "", 403},
		{"GET", "127.0.0.1", "/films", "cross-site", "", "", "", 403},
		{"HEAD", "127.0.0.1", "/films", "cross-site", "navigate", "document", "", 403},
		{"POST", "127.0.0.1", "/films", "cross-site", "navigate", "document", "", 403},
		{"POST", "127.0.0.1", "/api/v1/auth/login", "cross-site", "navigate", "document", "", 403},
		// Host and Origin checks still apply.
		{"GET", "attacker.example", "/films", "cross-site", "navigate", "document", "", 403},
		{"GET", "127.0.0.1", "/films", "cross-site", "navigate", "document", "https://attacker.example", 403},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, nil)
		r.Header.Set("Sec-Fetch-Site", tc.site)
		r.Header.Set("Sec-Fetch-Mode", tc.mode)
		r.Header.Set("Sec-Fetch-Dest", tc.dest)
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v: %d %q", tc, w.Code, w.Body.String())
			continue
		}
		if tc.want == 200 {
			if w.Body.String() != "shell" {
				t.Errorf("%s: body %q", tc.path, w.Body.String())
			}
			// The page still cannot be framed by the other site.
			if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
				t.Errorf("%s: CSP %q", tc.path, csp)
			}
		}
	}
}

// The HTTPS direct mode applies the same exception, still bound to the
// configured host and TLS.
func TestCrossSiteLinksOverHTTPS(t *testing.T) {
	n := networkConfig{PublicURL: "https://nas.example"}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := n.guard(ok, "", func(r *http.Request) bool { return r.URL.Path == "/films" })
	for _, tc := range []struct {
		target string
		tls    bool
		want   int
	}{
		{"https://nas.example/films", true, 204},
		{"https://nas.example/api/v1/status", true, 403},
		{"https://attacker.example/films", true, 403},
		{"http://nas.example/films", false, 403},
	} {
		r := httptest.NewRequest("GET", tc.target, nil)
		if !tc.tls {
			r.TLS = nil
		}
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Sec-Fetch-Dest", "document")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s: %d", tc.target, w.Code)
		}
	}
	// Without a page rule (access), nothing changes: cross-site stays refused.
	r := httptest.NewRequest("GET", "https://nas.example/films", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.Header.Set("Sec-Fetch-Dest", "document")
	w := httptest.NewRecorder()
	n.access(ok, "").ServeHTTP(w, r)
	if w.Code != 403 {
		t.Errorf("access without page rule: %d", w.Code)
	}
}
