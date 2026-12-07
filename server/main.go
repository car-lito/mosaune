package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"mosaune/resources"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// The UI is compiled once and included in the server executable.
var frontend = resources.Frontend

const version = "0.0.131"

type module struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Kinds []string `json:"kinds"`
	// Completed is the family's wording for a finished item ("regardé",
	// "écouté"), so shared screens never assume a media kind.
	Completed string `json:"-"`
	// Queued lists the family's kinds whose files the shared metadata queue
	// identifies automatically with a provider. Music is identified by its
	// tags and album associations, so it declares none.
	Queued []string `json:"-"`
	// Playlists lists the kinds whose files the family's playlists accept.
	// Storage, owner, revision, limits and covers are shared core primitives.
	Playlists []string `json:"-"`
	// Posters lists the family's kinds offering a poster choice (stored
	// artwork and provider images are shared primitives). Music shows album
	// covers through its own components, so it declares none.
	Posters []string `json:"-"`
}

// posterKind reports whether a family declares poster choice for kind.
func posterKind(kind string) bool {
	for _, m := range availableModules {
		for _, k := range m.Posters {
			if k == kind {
				return true
			}
		}
	}
	return false
}

// availableModules is the single host list of media families and the kinds
// they own. Shared services ask it (contentKind, kindModule, queuedKinds)
// instead of repeating kind names.
var availableModules = map[string]module{
	"video": {ID: "video", Name: "Films et séries", Kinds: []string{"films", "series"}, Completed: "regardé", Queued: []string{"films", "series"}, Posters: []string{"films", "series"}},
	"music": {ID: "music", Name: "Musique", Kinds: []string{"music"}, Completed: "écouté", Playlists: []string{"music"}},
}

// playlistKinds returns, sorted, the kinds families declare for playlists
// that allowed accepts (pass func(string) bool { return true } for all).
func playlistKinds(allowed func(string) bool) []string {
	kinds := []string{}
	for _, m := range availableModules {
		for _, k := range m.Playlists {
			if allowed(k) {
				kinds = append(kinds, k)
			}
		}
	}
	sort.Strings(kinds)
	return kinds
}

// canPlaylists reports whether the account may use playlists: it must have
// access to at least one kind a family declares for them.
func canPlaylists(ctx context.Context) bool {
	return len(playlistKinds(func(k string) bool { return canKind(ctx, k) })) > 0
}

// familyOrder is the display order of families (then of their declared
// kinds) in shared lists such as profiles. Families missing here follow,
// sorted by ID.
var familyOrder = []string{"video", "music"}

// familyKinds returns every kind declared by a family, in family order.
func familyKinds() []string {
	ids := []string{}
	listed := map[string]bool{}
	for _, id := range familyOrder {
		if _, ok := availableModules[id]; ok {
			ids = append(ids, id)
			listed[id] = true
		}
	}
	rest := []string{}
	for id := range availableModules {
		if !listed[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	kinds := []string{}
	for _, id := range append(ids, rest...) {
		kinds = append(kinds, availableModules[id].Kinds...)
	}
	return kinds
}

// queuedKinds returns, sorted, the kinds a family declares for the metadata
// queue and that the enabled modules allow.
func queuedKinds(allowed func(string) bool) []string {
	kinds := []string{}
	for _, m := range availableModules {
		for _, k := range m.Queued {
			if allowed(k) {
				kinds = append(kinds, k)
			}
		}
	}
	sort.Strings(kinds)
	return kinds
}

// kindModule returns the family owning a media kind.
func kindModule(kind string) (module, bool) {
	for _, m := range availableModules {
		for _, k := range m.Kinds {
			if k == kind {
				return m, true
			}
		}
	}
	return module{}, false
}

func enabledModules(value string) ([]module, error) {
	available := availableModules
	result := []module{}
	seen := map[string]bool{}
	for _, entry := range strings.Split(value, ",") {
		id := strings.TrimSpace(entry)
		if id == "" || seen[id] {
			continue
		}
		m, exists := available[id]
		if !exists {
			return nil, fmt.Errorf("module inconnu : %s (video, music)", id)
		}
		result = append(result, m)
		seen[id] = true
	}
	return result, nil
}

func newHandler(ui fs.FS, modules []module, catalog *catalog) http.Handler {
	return newNetworkHandler(ui, modules, catalog, networkConfig{})
}

func newNetworkHandler(ui fs.FS, modules []module, catalog *catalog, network networkConfig) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": version})
	})
	secured := &secureMux{ServeMux: mux, c: catalog}
	token := libraryRoutes(secured, catalog, modules)
	catalog.accountRoutes(secured)
	catalog.extensionRoutes(secured)
	catalog.authRoutes(mux, token)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.Handle("GET /", appShell(ui))
	// A page opened from a link on another site is accepted only when the
	// application shell itself answers it (see pageNavigation).
	page := func(r *http.Request) bool {
		_, pattern := mux.Handler(r)
		return pattern == "GET /" && appShellPage(ui, r.URL.Path)
	}
	guarded := network.guard(catalog.authenticated(mux), token, page)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
		guarded.ServeHTTP(w, r)
	})
}

func run() error {
	port := flag.Int("port", 47831, "port d’écoute")
	listen := flag.String("listen", envDefault("MOSAUNE_LISTEN", "127.0.0.1"), "adresse IP d’écoute")
	publicURL := flag.String("public-url", os.Getenv("MOSAUNE_PUBLIC_URL"), "origine HTTPS exacte utilisée par les clients")
	cert := flag.String("tls-cert", os.Getenv("MOSAUNE_TLS_CERT"), "certificat HTTPS PEM avec sa chaîne")
	key := flag.String("tls-key", os.Getenv("MOSAUNE_TLS_KEY"), "clé privée HTTPS PEM")
	ca := flag.String("tls-ca", os.Getenv("MOSAUNE_TLS_CA"), "autorité locale optionnelle pour le contrôle de santé")
	healthcheck := flag.Bool("healthcheck", false, "vérifier le serveur déjà démarré, puis quitter")
	moduleList := flag.String("modules", "video,music", "modules actifs : video,music")
	providerList := flag.String("providers", envDefault("MOSAUNE_PROVIDERS", "tmdb,musicbrainz"), "adaptateurs fournisseurs approuvés chargés : tmdb,musicbrainz ou none ; ne supprime pas les données existantes. Les fournisseurs installés par paquet suivent leur propre activation")
	initialMedia := flag.String("initial-media", envDefault("MOSAUNE_INITIAL_MEDIA", "films,series,music"), "familles à installer sur un nouveau catalogue : films,series,music ou none")
	initialHome := flag.Bool("initial-home", true, "installer l’écran d’accueil sur un nouveau catalogue")
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	dataDir := flag.String("data-dir", envDefault("MOSAUNE_DATA_DIR", filepath.Join(filepath.Dir(executable), "data")), "dossier du catalogue SQLite")
	recoverName := flag.String("recover-admin", "", "récupérer le compte administrateur indiqué")
	extensionSafeMode := flag.Bool("safe-mode", false, "démarrer sans appliquer les extensions externes")
	exportFamilies := flag.String("export-family-repository", "", "exporter un dépôt d’exemples de familles vers un nouveau dossier, puis quitter")
	flag.Parse()
	if *exportFamilies != "" {
		return exportFamilyRepository(*exportFamilies)
	}
	network := networkConfig{Listen: *listen, Port: *port, PublicURL: *publicURL, Cert: *cert, Key: *key, CA: *ca}
	if err := network.validate(); err != nil {
		return err
	}
	if *healthcheck {
		return network.healthcheck()
	}
	tlsConfig, err := network.loadTLS()
	if err != nil {
		return err
	}
	modules, err := enabledModules(*moduleList)
	if err != nil {
		return err
	}
	initialSelection, err := parseInitialMedia(*initialMedia, *initialHome)
	if err != nil {
		return err
	}
	providers, err := selectMetadataProviders(*providerList, suppliedMetadataProviders())
	if err != nil {
		return err
	}
	ui, err := fs.Sub(frontend, "web/dist")
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", network.address())
	if err != nil {
		return fmt.Errorf("impossible de démarrer le serveur : %w", err)
	}
	defer listener.Close()
	catalog, err := openCatalogWithComposition(*dataDir, providers, initialSelection)
	if err != nil {
		listener.Close()
		return fmt.Errorf("catalogue : %w", err)
	}
	defer catalog.close()
	catalog.extensionSafeMode = *extensionSafeMode
	if *recoverName != "" {
		var id string
		if catalog.db.QueryRow(`SELECT id FROM accounts WHERE name=? COLLATE NOCASE`, *recoverName).Scan(&id) != nil {
			return errors.New("administrateur inconnu")
		}
		a, e := catalog.account(context.Background(), id)
		if e != nil || !a.Admin {
			return errors.New("administrateur requis")
		}
		catalog.auth.recovery = a.Name
		catalog.auth.code = rand.Text()
	}
	if catalog.auth.code != "" {
		log.Printf("Code unique de configuration / récupération : %s", catalog.auth.code)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Handler: newNetworkHandler(ui, modules, catalog, network), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		allowed := func(kind string) bool {
			for _, m := range modules {
				for _, k := range m.Kinds {
					if k == kind {
						return true
					}
				}
			}
			return false
		}
		metadataDone := make(chan struct{})
		go func() { defer close(metadataDone); catalog.metadataWorker(ctx, allowed) }()
		catalog.acquisitionWorker(ctx, allowed)
		<-metadataDone
	}()
	defer func() { stop(); <-workerDone }()
	log.Printf("Mosaune %s — %s — Ctrl+C pour arrêter", version, network.origin())
	return serveHTTP(ctx, server, listener, tlsConfig)
}

func envDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
