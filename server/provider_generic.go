package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	video "mosaune/extensionkit/capabilities/video/v1"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"mosaune/extensionkit/configuration"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/registry"
	runtime "mosaune/extensionkit/runtime"
	"mosaune/extensionkit/transport"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// genericProvider is the host's generic adapter for provider packages using
// the metadata.v1 profile (E3 lot 2). Everything specific to a provider comes
// from its signed package: identity, served kinds, module, settings, sources,
// image references, discovery, identifier routes and video links. The host
// only enforces the contracts:
//   - the module answers metadata.search.v1 and metadata.video-details.v1,
//     and metadata.video-catalog.v1 for what it declares
//     (provider_generic_catalogue.go);
//   - its only network access is metadata.http.v1/get on a declared JSON
//     source, with credentials added by the host and a request budget;
//   - images are fetched by the host from the declared image source;
//   - results are validated, then copied field by field into the catalogue.
//
// No server code names a generic provider.
type genericProvider struct {
	id     string
	owner  *catalog
	state  providerLifecycle
	gate   chan struct{} // serializes module calls and package changes
	mu     sync.Mutex    // guards pack, last and engine
	pack   *packageformat.Package
	last   packageformat.Manifest // last known manifest, kept after removal
	engine *runtime.Engine
	client *http.Client
	rate   providerRateGate
	// An approved slot (TMDB) sets its own profile and official keys, and the
	// module identities repositories may deliver to it. Nil means a community
	// provider: generic profile, trusted keys, no repository binding.
	validate      packageformat.Validator
	keys          func() []trustedKey
	repositoryIDs []string
	// handedOver: the installed package now needs another adapter; this one
	// stays unavailable until the catalogue recomposes the slot.
	handedOver bool
}

var errGenericUnavailable = errors.New("Le module du fournisseur ne démarre pas. Vérifiez ou restaurez son paquet dans Extensions.")

const (
	genericSearchBudget  = 2
	genericDetailsBudget = 6
)

var genericQueryKey = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// Image references: a path on the declared image source.
var genericImageRef = regexp.MustCompile(`^/[A-Za-z0-9_./-]{1,250}\.(?:jpg|jpeg|png|webp)$`)

func newGenericProvider(c *catalog, id string) *genericProvider {
	return &genericProvider{id: id, owner: c, state: providerLifecycle{moduleUnavailable: true}, gate: make(chan struct{}, 1),
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: genericRedirectPolicy}}
}

// genericRedirectPolicy is the client's base rule: https only. Each call then
// checks the hop against its source's declarations (genericSourceCall).
func genericRedirectPolicy(next *http.Request, _ []*http.Request) error {
	if next.URL.Scheme != "https" {
		return errors.New("redirection refusée")
	}
	return nil
}

var errUndeclaredRedirect = errors.New("Redirection non déclarée par le fournisseur refusée.")

// genericSourceCall prepares a request on a declared source. A source follows
// only the redirects it declares (transport.Source.Redirects and
// RedirectDomains), none otherwise,
// not even towards its own origin.
func (p *genericProvider) genericSourceCall(source transport.Source, path string, params url.Values, secret string) (providerHTTPCall, error) {
	// Per-source consent, checked before any network or cache access.
	if !p.state.sourceAllowed(source) {
		return providerHTTPCall{}, errSourceAccessDenied
	}
	call, err := providerSourceCall(p.client, &p.rate, source, path, params, secret)
	if err == nil && len(source.Redirects) == 0 && len(source.RedirectDomains) == 0 {
		call.Redirect = func(*url.URL) error { return errUndeclaredRedirect }
	}
	return call, err
}

// reservedProviderIDs are the identities of the approved host adapters: a
// package can never take one, even when that adapter is not composed.
func reservedProviderIDs() map[string]bool {
	ids := map[string]bool{}
	for _, f := range suppliedMetadataProviders() {
		ids[f.ID] = true
	}
	return ids
}

// testPackageTrust is nil in production; tests set it to reopen a catalogue
// whose packages are signed with a test key.
var testPackageTrust func() []trustedKey

func (c *catalog) providerTrust() []trustedKey {
	if c.packageTrust != nil {
		return c.packageTrust()
	}
	return officialProviderKeys()
}

// genericProfile accepts a metadata.v1 package declared for this provider.
func genericProfile(id string) packageformat.Validator {
	return func(m packageformat.Manifest, core string) error {
		if err := packageformat.ValidateGeneric(m, core); err != nil {
			return err
		}
		if m.Provider.ID != id {
			return errors.New("Ce paquet est destiné à un autre fournisseur.")
		}
		return nil
	}
}

func (p *genericProvider) host() providerPackageHost {
	h := providerPackageHost{db: p.owner.db, provider: p.id, validate: genericProfile(p.id), keys: p.owner.providerTrust}
	if p.validate != nil {
		h.validate, h.keys = p.validate, p.keys
	}
	return h
}

// replaced reports a stopped adapter (replaced by a recomposition, or shut
// down): it accepts no mutation any more.
func (p *genericProvider) replaced() bool {
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	return p.state.closed
}

// loadedChecksum is the package this adapter runs ("" when none).
func (p *genericProvider) loadedChecksum() string {
	_, pack := p.manifest()
	if pack == nil {
		return ""
	}
	return pack.Checksum
}

func (p *genericProvider) repositoryPackageIDs() []string {
	return append([]string(nil), p.repositoryIDs...)
}

// serves reports whether a package runs on this adapter.
func servedByGeneric(m packageformat.Manifest) bool {
	return m.Adapter == packageformat.GenericAdapter && m.Provider != nil
}

func (p *genericProvider) manifest() (packageformat.Manifest, *packageformat.Package) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last, p.pack
}

func (p *genericProvider) Info() ProviderInfo {
	m, _ := p.manifest()
	info := ProviderInfo{ID: p.id, Name: p.id, ContractVersion: 1, Kinds: []string{}, NetworkHosts: []string{}}
	if m.Provider == nil {
		return info
	}
	info.Name = m.Name
	info.Kinds = append(info.Kinds, m.Provider.Kinds...)
	info.Website = m.Provider.Website
	info.Attribution = m.Provider.Attribution
	info.AttributionLogo = m.Provider.AttributionLogo
	info.DetailVersion = m.Provider.DetailVersion
	if m.Transport != nil {
		// Redirect destinations are shown like base origins: the consent covers both.
		info.NetworkHosts = append(info.NetworkHosts, m.Transport.Hosts()...)
		for _, s := range m.Transport.Sources {
			info.RequiresCredential = info.RequiresCredential || s.Auth != ""
		}
	}
	return info
}

func (p *genericProvider) lifecycle() *providerLifecycle { return &p.state }

// StartMetadataProvider reads the installed package and the administrator's
// choices. An unreadable package leaves this provider unavailable without
// stopping the server: it can still be updated or removed.
func (p *genericProvider) StartMetadataProvider(ctx context.Context) error {
	pack, err := p.host().installed(ctx)
	if err != nil {
		if err != sql.ErrNoRows {
			log.Printf("Fournisseur %s indisponible : paquet illisible.", p.id)
		}
		return nil
	}
	if !servedByGeneric(pack.Manifest) {
		return nil // composed by its approved adapter instead
	}
	var enabled bool
	_ = p.owner.db.QueryRowContext(ctx, `SELECT enabled FROM provider_runtime WHERE id=?`, p.id).Scan(&enabled)
	// A provider state stored by an approved adapter (TMDB's provider switch)
	// is kept: a disabled provider stays disabled.
	active := true
	if err = p.owner.db.QueryRowContext(ctx, `SELECT enabled FROM provider_states WHERE id=?`, p.id).Scan(&active); err != nil && err != sql.ErrNoRows {
		return err
	}
	p.mu.Lock()
	p.pack, p.last = &pack, pack.Manifest
	p.mu.Unlock()
	p.state.mu.Lock()
	p.state.moduleUnavailable = false
	p.state.disabled = !enabled || !active
	p.state.mu.Unlock()
	if access := p.ServiceAccess(); access.valid() {
		return access.load(ctx)
	}
	return nil
}

func (p *genericProvider) CloseMetadataProvider() error {
	// Under the mutations' lock: an activation, consent or package change is
	// either finished (committed before a replacing adapter loads the stored
	// state) or refused afterwards as replaced (#9, #10).
	p.state.changes.Lock()
	p.state.stop()
	p.state.changes.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.engine != nil {
		err := p.engine.Close()
		p.engine = nil
		return err
	}
	return nil
}

func (p *genericProvider) closeEngine() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.engine != nil {
		_ = p.engine.Close()
		p.engine = nil
	}
}

// setProviderEnabled activates or pauses the installed module. The choice is
// written only if the package that was shown is still the installed one.
func (p *genericProvider) setProviderEnabled(ctx context.Context, enabled bool) error {
	p.state.changes.Lock()
	defer p.state.changes.Unlock()
	if p.replaced() { // replaced adapter, even without a package left to write for
		return errProviderReplaced
	}
	_, pack := p.manifest()
	if pack == nil {
		if enabled {
			return errors.New("Le paquet de ce fournisseur est absent. Réinstallez-le depuis les extensions.")
		}
		return nil
	}
	if enabled && p.owner.extensionSafeMode {
		return errors.New("Le mode de secours empêche l’activation des extensions.")
	}
	// Same order as providerCommit: lifecycle lock, then the write. No result
	// may commit between the paused state being stored and applied.
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	if p.state.closed { // replaced adapter: the write would miss the current one
		return errProviderReplaced
	}
	tx, err := p.owner.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.New("État du fournisseur non enregistré.")
	}
	defer tx.Rollback()
	var checksum string
	if err = tx.QueryRowContext(ctx, `SELECT checksum FROM provider_packages WHERE id=?`, p.id).Scan(&checksum); err != nil || checksum != pack.Checksum {
		return errProviderPackageChanged
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO provider_runtime(id,enabled) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled`, p.id, enabled); err != nil {
		return errors.New("État du fournisseur non enregistré.")
	}
	// One switch here: a provider state kept from an approved adapter follows it.
	if _, err = tx.ExecContext(ctx, `UPDATE provider_states SET enabled=? WHERE id=?`, enabled, p.id); err != nil {
		return errors.New("État du fournisseur non enregistré.")
	}
	store := registry.SQLStore{DB: tx}
	s, err := store.Load(ctx)
	if err == nil {
		err = registryWanted(ctx, store, s, pack.Manifest.Descriptor.ID, enabled)
	}
	if err != nil || tx.Commit() != nil {
		return errors.New("État du fournisseur non enregistré.")
	}
	p.state.disabled = !enabled
	if !enabled {
		for _, cancel := range p.state.calls {
			cancel(errProviderDisabled)
		}
		p.closeEngine()
	}
	return nil
}

func (p *genericProvider) providerRuntime() map[string]bool {
	_, pack := p.manifest()
	p.mu.Lock()
	loaded := p.engine != nil
	p.mu.Unlock()
	runtime := map[string]bool{"installed": pack != nil, "enabled": providerEnabled(p), "loaded": loaded, "safeMode": p.owner.extensionSafeMode}
	// Network consent, as the provider card shows it (an update that requests
	// a new service waits for the administrator's consent).
	if access := p.ServiceAccess(); access.valid() {
		p.state.mu.Lock()
		runtime["serviceAccess"] = !p.state.accessDenied
		// Every declared source consented (an update may add a source that
		// waits for the administrator while the others keep working).
		if access.sources != nil && !p.state.accessDenied {
			all := true
			for _, s := range access.sources {
				all = all && p.state.sources[s.ID] == sourceFingerprint(s)
			}
			runtime["sourceAccess"] = all
		}
		p.state.mu.Unlock()
	}
	return runtime
}

// acquire returns the module engine for one call, started on demand with the
// registry's choices. The caller releases the gate.
func (p *genericProvider) acquire(ctx context.Context) (*runtime.Engine, packageformat.Package, func(), error) {
	select {
	case p.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, packageformat.Package{}, nil, context.Cause(ctx)
	}
	release := func() { <-p.gate }
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pack == nil || p.owner.extensionSafeMode {
		release()
		return nil, packageformat.Package{}, nil, errProviderModuleUnavailable
	}
	if p.engine == nil {
		entry, _, err := p.host().registered(ctx, *p.pack)
		if err != nil || !entry.Enabled {
			release()
			return nil, packageformat.Package{}, nil, errGenericUnavailable
		}
		engine, err := prepareProviderEngineFor(ctx, p.id, p.pack.Manifest.Descriptor, p.pack.Code, true, entry.Choices)
		if err != nil {
			release()
			return nil, packageformat.Package{}, nil, extensionFailure(ctx, err, errGenericUnavailable)
		}
		p.engine = engine
	}
	return p.engine, *p.pack, release, nil
}

// settings reads the module's own settings (public values and secrets).
func (p *genericProvider) settings(ctx context.Context, pack packageformat.Package) (configuration.Bound, error) {
	return (configuration.SQLStore{DB: p.owner.db}).For(pack.Manifest.Descriptor.ID)
}

// profile applies the language and region chosen in the module's settings.
func (p *genericProvider) profile(ctx context.Context, pack packageformat.Package) (transport.Profile, error) {
	if pack.Manifest.Transport == nil {
		return transport.Profile{Version: 1, Language: appLanguage, Region: "FR"}, nil
	}
	profile := *pack.Manifest.Transport
	if profile.LanguageSetting == "" && profile.RegionSetting == "" {
		return profile, nil
	}
	store, err := p.settings(ctx, pack)
	if err != nil {
		return profile, err
	}
	state, err := store.Read(ctx)
	if err != nil {
		return profile, err
	}
	for key, target := range map[string]*string{profile.LanguageSetting: &profile.Language, profile.RegionSetting: &profile.Region} {
		if raw := state.Values[key]; key != "" && len(raw) > 0 {
			if json.Unmarshal(raw, target) != nil {
				return profile, errors.New("Réglages du fournisseur invalides.")
			}
		}
	}
	return profile, nil
}

// fetch is the host side of metadata.http.v1/get: a GET on a declared JSON
// source. The module chooses neither the host, the method, the headers nor
// the credential; the response must be JSON.
func (p *genericProvider) fetch(ctx context.Context, pack packageformat.Package, profile transport.Profile, operation string, raw json.RawMessage) (json.RawMessage, error) {
	var request struct {
		Source string            `json:"source"`
		Path   string            `json:"path"`
		Query  map[string]string `json:"query"`
	}
	deny := errors.New("Requête du module refusée par Mosaune.")
	if operation != "get" || protocol.DecodeOne(raw, &request) != nil || len(request.Path) > 512 || len(request.Query) > 16 {
		return nil, deny
	}
	source, err := profile.Source(request.Source)
	if err != nil || source.Format != "json" {
		return nil, deny
	}
	params := url.Values{}
	for key, value := range request.Query {
		if !genericQueryKey.MatchString(key) || len(value) > 512 || !utf8.ValidString(value) || (source.QueryKey != "" && key == source.QueryKey) {
			return nil, deny
		}
		params.Set(key, value)
	}
	secret := ""
	if source.Auth != "" {
		store, e := p.settings(ctx, pack)
		if e != nil {
			return nil, e
		}
		secret, _ = store.Secret(ctx, source.Credential)
	}
	call, err := p.genericSourceCall(source, request.Path, params, secret)
	if err != nil {
		return nil, err
	}
	call.DB = p.owner.db
	call.Provider = p.id
	call.BeforeCommit = providerCommit
	call.Validate = func(body []byte) error {
		if !json.Valid(body) {
			return errors.New("Réponse de la source illisible.")
		}
		return nil
	}
	body, status, err := fetchProviderHTTP(ctx, call)
	switch {
	case status == 401 || status == 403:
		return nil, errors.New("La source refuse la connexion. Vérifiez les réglages du fournisseur.")
	case status == 429:
		return nil, errors.New("La source demande une pause. Réessayez plus tard.")
	}
	return body, err
}

// call runs one module operation with the bounded HTTP service. A service
// failure is reported only when the module could not answer.
// build receives the profile (language and region from the module's settings)
// and the package being called, which may differ from an earlier snapshot.
func (p *genericProvider) call(ctx context.Context, capability, operation string, build func(transport.Profile, packageformat.Package) (any, error), budget int) (json.RawMessage, error) {
	engine, pack, release, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	profile, err := p.profile(ctx, pack)
	if err != nil {
		return nil, err
	}
	input, err := build(profile, pack)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(input)
	var serviceErr error
	grants := runtime.ServiceGrants{}
	// Budget 0: the module only decides (image workflow steps); the host runs
	// the requests, so no service is granted during the call.
	if budget == 0 {
		budget = 1
	} else if len(pack.Manifest.Descriptor.Services) == 1 {
		grants[packageformat.HTTPService] = func(call context.Context, op string, request json.RawMessage) (json.RawMessage, error) {
			body, e := p.fetch(call, pack, profile, op, request)
			if e != nil && serviceErr == nil {
				serviceErr = e
			}
			return body, e
		}
	}
	out, err := engine.CallWithServiceBudget(ctx, pack.Manifest.Descriptor.ID, protocol.Request{Protocol: 1, ID: "generic-" + operation, Capability: capability, Operation: operation, Payload: raw}, grants, budget)
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	if err != nil {
		return nil, extensionFailure(ctx, err, errors.New("Consultation interrompue ou module du fournisseur indisponible."))
	}
	if out.Response.Error != nil {
		if serviceErr != nil {
			return nil, serviceErr
		}
		return nil, errors.New("Le module du fournisseur n’a pas pu répondre.")
	}
	return out.Response.Result, nil
}

func (p *genericProvider) Search(ctx context.Context, _ string, q MetadataQuery) ([]MetadataCandidate, error) {
	if q.Kind == "music" && p.musicProvider() {
		return p.musicSearch(ctx, q)
	}
	return providerResult(ctx, p, func(ctx context.Context) ([]MetadataCandidate, error) {
		query := metadata.Query{Kind: q.Kind, Title: q.Title, Year: q.Year, Language: "xx"}
		if query.Validate() != nil || !supportsProvider(p, q.Kind) {
			return nil, errors.New("Recherche invalide pour ce fournisseur.")
		}
		raw, err := p.call(ctx, metadata.SearchCapability, "search", func(t transport.Profile, _ packageformat.Package) (any, error) {
			query.Language = t.Language
			return query, nil
		}, genericSearchBudget)
		if err != nil {
			return nil, err
		}
		var result metadata.SearchResult
		if protocol.DecodeOne(raw, &result) != nil || result.Validate() != nil {
			return nil, errors.New("Résultats du fournisseur invalides.")
		}
		candidates := make([]MetadataCandidate, 0, len(result.Items))
		for _, item := range result.Items {
			candidates = append(candidates, MetadataCandidate{Presentation: item.Presentation, ID: item.ID, Title: item.Title, OriginalTitle: item.OriginalTitle, Year: item.Year, Overview: item.Overview})
		}
		return candidates, nil
	})
}

func (p *genericProvider) validImage(ref string) bool {
	if ref == "" {
		return true
	}
	m, _ := p.manifest()
	if strings.HasPrefix(ref, visual.Prefix) {
		return visualRef(m, ref)
	}
	return m.Provider != nil && m.Provider.Images != "" && genericImageRef.MatchString(ref) && !strings.Contains(ref, "//") && !strings.Contains(ref, "/.")
}

func (p *genericProvider) Details(ctx context.Context, _ string, s MetadataSelection) (Metadata, error) {
	if s.Kind == "music" && p.musicProvider() {
		return p.musicDetails(ctx, s.ID)
	}
	return providerResult(ctx, p, func(ctx context.Context) (Metadata, error) {
		selection := video.Selection{ID: s.ID, Kind: s.Kind, Season: s.Season, Episode: s.Episode, Language: "xx"}
		if selection.Validate() != nil || !supportsProvider(p, s.Kind) {
			return Metadata{}, errors.New("Sélection invalide pour ce fournisseur.")
		}
		var videos *packageformat.VideoLinks
		detailVersion := 0
		raw, err := p.call(ctx, video.DetailsCapability, "details", func(t transport.Profile, pack packageformat.Package) (any, error) {
			selection.Language = t.Language
			videos = pack.Manifest.Provider.Videos
			detailVersion = pack.Manifest.Provider.DetailVersion
			return selection, nil
		}, genericDetailsBudget)
		if err != nil {
			return Metadata{}, err
		}
		invalid := errors.New("Fiche du fournisseur invalide.")
		var d video.Details
		if protocol.DecodeOne(raw, &d) != nil || d.Validate() != nil || d.Season != s.Season || d.Episode != s.Episode || (s.Kind == "series") != (d.Series != "") || !p.validImage(d.ArtworkRef) {
			return Metadata{}, invalid
		}
		// External video links: only the declared form, with the declared
		// thumbnail reference; nothing without a declaration.
		trailers := []Trailer{}
		for _, t := range d.Trailers {
			trailer, ok := declaredTrailer(videos, t)
			if !ok {
				return Metadata{}, invalid
			}
			trailer.Thumbnail = assetURL(p.id, trailer.Thumbnail)
			trailers = append(trailers, trailer)
		}
		// Field-by-field copy: provenance, image addresses and catalogue state
		// are written by the host, never taken from the module.
		m := Metadata{Presentation: d.Presentation, Title: d.Title, Series: d.Series, Season: d.Season, Episode: d.Episode, Year: d.Year, Overview: d.Overview, ArtworkRef: d.ArtworkRef,
			Cast: d.Cast, Genres: d.Genres, Runtime: d.Runtime, Tagline: d.Tagline, Rating: d.Rating, VoteCount: d.VoteCount, Status: d.Status, ReleaseDate: d.ReleaseDate, Countries: d.Countries, Languages: d.Languages}
		for _, c := range d.Contributors {
			if !p.validImage(c.Image) {
				return Metadata{}, invalid
			}
			m.Contributors = append(m.Contributors, Contributor{ID: c.ID, Name: c.Name, Role: c.Role, Image: assetURL(p.id, c.Image)})
		}
		for _, season := range d.Seasons {
			if !p.validImage(season.Image) {
				return Metadata{}, invalid
			}
			m.Seasons = append(m.Seasons, SeasonInfo{Number: season.Number, Name: season.Name, Episodes: season.Episodes, Image: assetURL(p.id, season.Image)})
		}
		if len(trailers) > 0 {
			m.Trailers = trailers
		}
		m.Provider = p.id
		m.ProviderID = s.ID
		m.MatchState = "matched"
		m.DetailVersion = detailVersion
		m.Origins = map[string]string{"title": p.id, "year": p.id, "overview": p.id, "cast": p.id, "genres": p.id, "image": p.id}
		return m, nil
	})
}

// Artwork fetches a declared image reference from the package's image source.
func (p *genericProvider) Artwork(ctx context.Context, _ string, ref string) ([]byte, error) {
	return providerResult(ctx, p, func(ctx context.Context) ([]byte, error) {
		m, pack := p.manifest()
		if pack == nil || p.owner.extensionSafeMode {
			return nil, errProviderModuleUnavailable
		}
		if strings.HasPrefix(ref, visual.Prefix) {
			data, _, err := p.runVisual(ctx, ref)
			return data, err
		}
		sourceID, path := m.Provider.Images, ref
		if key, ok := videoThumbnailKey(m.Provider.Videos, ref); ok {
			sourceID, path = m.Provider.Videos.Thumbnails, strings.Replace(m.Provider.Videos.ThumbnailPath, "{key}", key, 1)
		} else if ref == "" || !p.validImage(ref) {
			return nil, errors.New("Image du fournisseur invalide.")
		}
		source, err := m.Transport.Source(sourceID)
		if err != nil {
			return nil, err
		}
		call, err := p.genericSourceCall(source, path, nil, "")
		if err != nil {
			return nil, err
		}
		body, _, err := fetchProviderHTTP(ctx, call)
		return body, err
	})
}

func (p *genericProvider) ImageReferenceKinds(ref string) []string {
	m, _ := p.manifest()
	if _, video := videoThumbnailKey(videoLinks(m), ref); !video && (ref == "" || !p.validImage(ref)) {
		return nil
	}
	return p.Info().Kinds
}

func videoLinks(m packageformat.Manifest) *packageformat.VideoLinks {
	if m.Provider == nil {
		return nil
	}
	return m.Provider.Videos
}

// videoThumbnailKey reads a declared thumbnail reference (ref:key).
func videoThumbnailKey(v *packageformat.VideoLinks, ref string) (string, bool) {
	if v == nil || v.Thumbnails == "" {
		return "", false
	}
	key, ok := strings.CutPrefix(ref, v.Ref+":")
	return key, ok && packageformat.VideoKey.MatchString(key)
}

// declaredTrailer accepts a trailer only in the declared form: the declared
// address followed by a key, and the thumbnail reference of that same key.
func declaredTrailer(v *packageformat.VideoLinks, t video.Trailer) (Trailer, bool) {
	if v == nil {
		return Trailer{}, false
	}
	key, ok := strings.CutPrefix(t.URL, v.Watch)
	if !ok || !packageformat.VideoKey.MatchString(key) || strings.TrimSpace(t.Name) == "" {
		return Trailer{}, false
	}
	// Structural check as well as the format's rule: the final address keeps
	// the declared scheme and authority, whatever the declared template.
	declared, e1 := url.Parse(v.Watch)
	final, e2 := url.Parse(v.Watch + key)
	if e1 != nil || e2 != nil || final.Scheme != declared.Scheme || final.Host != declared.Host || final.User != nil || final.Fragment != "" || declared.Host == "" {
		return Trailer{}, false
	}
	thumbnail := ""
	if t.Thumbnail != "" {
		if got, ok := videoThumbnailKey(v, t.Thumbnail); !ok || got != key {
			return Trailer{}, false
		}
		thumbnail = t.Thumbnail
	}
	return Trailer{Name: t.Name, URL: v.Watch + key, Language: t.Language, Thumbnail: thumbnail}, true
}

func (p *genericProvider) ConfigurationOwner() string {
	m, _ := p.manifest()
	return m.Descriptor.ID
}

func (p *genericProvider) Configuration(ctx context.Context) (configurationBinding, error) {
	owner := p.ConfigurationOwner()
	if owner == "" {
		return configurationBinding{}, sql.ErrNoRows
	}
	return providerPackageConfiguration(ctx, p.owner.db, p.id, owner, p.parseProviderPackage)
}

// credentialField is the secret field of the first authenticated source.
func (p *genericProvider) credentialField() (packageformat.Package, string, bool) {
	_, pack := p.manifest()
	if pack == nil || pack.Manifest.Transport == nil {
		return packageformat.Package{}, "", false
	}
	for _, s := range pack.Manifest.Transport.Sources {
		if s.Auth != "" {
			return *pack, s.Credential, true
		}
	}
	return packageformat.Package{}, "", false
}

func (p *genericProvider) ReadCredential(ctx context.Context) (string, error) {
	pack, field, ok := p.credentialField()
	if !ok {
		return "", nil
	}
	store, err := p.settings(ctx, pack)
	if err != nil {
		return "", err
	}
	return store.Secret(ctx, field)
}

// WriteCredential only clears: setting a value goes through the declared form.
func (p *genericProvider) WriteCredential(ctx context.Context, secret string) error {
	pack, field, ok := p.credentialField()
	if !ok || secret != "" {
		return errProviderSettingsUnavailable
	}
	store, err := p.settings(ctx, pack)
	if err != nil {
		return err
	}
	return store.Apply(ctx, configuration.Patch{ClearSecrets: []string{field}})
}

// ServiceAccess exposes the package's declared network service to the
// administrator. Register never grants it: access starts refused.
func (p *genericProvider) ServiceAccess() providerServiceAccess {
	m, _ := p.manifest()
	return p.accessFor(m)
}

// accessFor describes the network access a manifest declares, also for a
// candidate package shown before installation.
func (p *genericProvider) accessFor(m packageformat.Manifest) providerServiceAccess {
	access := providerServiceAccess{db: p.owner.db, owner: m.Descriptor.ID, lifecycle: &p.state}
	if len(m.Descriptor.Services) != 1 || m.Transport == nil {
		return access
	}
	hosts := m.Transport.Hosts()
	if servedByGeneric(m) {
		access.sources = append([]transport.Source{}, m.Transport.Sources...)
		access.provider = p.id
	}
	access.services = []extensionServiceView{{Name: packageformat.HTTPService, Label: "Consulter " + m.Name, Description: "Recherches, fiches et images depuis " + strings.Join(hosts, ", ") + ". Les clés restent gérées par Mosaune. Retirer cet accès arrête aussi les consultations en cours ; les fiches déjà enregistrées restent disponibles.", Operations: []string{"get"}}}
	return access
}

func (p *genericProvider) parseProviderPackage(raw []byte) (packageformat.Package, error) {
	pack, _, err := p.host().parse(raw)
	return pack, err
}
func (p *genericProvider) packageSigner() string {
	keys := p.host().keys()
	if len(keys) == 0 {
		return ""
	}
	return keys[0].Label
}
func (p *genericProvider) packageState(ctx context.Context) (providerPackageState, error) {
	return p.host().state(ctx, p.providerRuntime())
}
func (p *genericProvider) installedPackage(ctx context.Context) (packageformat.Package, error) {
	return p.host().installed(ctx)
}

// keepsActivation: a new provider starts paused, an update keeps its state.
func (p *genericProvider) keepsActivation(exists bool) bool { return exists && providerEnabled(p) }

func (p *genericProvider) packageActivation(ctx context.Context) (bool, error) {
	return p.host().activation(ctx, p.keepsActivation)
}

// installPackage replaces the package after its startup check. A new
// provider starts paused; an update keeps the administrator's choice. Calls
// started with the previous package are cancelled.
func (p *genericProvider) installPackage(ctx context.Context, pack packageformat.Package, expected string, rollback bool) error {
	if p.owner.extensionSafeMode {
		return errors.New("Quittez le mode de secours pour installer ou restaurer un module.")
	}
	p.state.changes.Lock()
	defer p.state.changes.Unlock()
	if p.replaced() {
		return errProviderReplaced
	}
	select {
	case p.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.gate }()
	// Results prepared with the current package must not commit once it is
	// replaced: cancel them before, and again after, the replacement.
	p.cancelCalls(errProviderPackageChanged)
	candidate, enabled, err := p.host().install(ctx, pack, expected, rollback, p.keepsActivation)
	if err != nil {
		return err
	}
	if !servedByGeneric(pack.Manifest) {
		// An approved slot's package for its other adapter (TMDB tmdb.v1, for
		// example a restoration): stored, but not run here. The catalogue
		// recomposes the slot; until then nothing runs.
		_ = candidate.Close()
		p.mu.Lock()
		if p.engine != nil {
			_ = p.engine.Close()
		}
		p.engine, p.pack, p.handedOver = nil, nil, true
		p.mu.Unlock()
		p.state.mu.Lock()
		p.state.moduleUnavailable = true
		for _, cancel := range p.state.calls {
			cancel(errProviderPackageChanged)
		}
		p.state.mu.Unlock()
		return nil
	}
	p.mu.Lock()
	if p.engine != nil {
		_ = p.engine.Close()
	}
	p.engine = nil
	if enabled {
		p.engine = candidate
	} else {
		_ = candidate.Close()
	}
	p.pack, p.last = &pack, pack.Manifest
	p.mu.Unlock()
	p.state.mu.Lock()
	p.state.moduleUnavailable = false
	p.state.disabled = !enabled
	for _, cancel := range p.state.calls {
		cancel(errProviderPackageChanged)
	}
	p.state.mu.Unlock()
	// An update may request a new service: it starts refused.
	if access := p.ServiceAccess(); access.valid() {
		return access.load(ctx)
	}
	return nil
}

func (p *genericProvider) rollbackPackage(ctx context.Context, current, previous string) error {
	pack, err := p.host().previousPackage(ctx, previous)
	if err != nil {
		return err
	}
	return p.installPackage(ctx, pack, current, true)
}

// removePackage keeps settings, credentials, consents and stored metadata.
func (p *genericProvider) removePackage(ctx context.Context, checksum string) error {
	p.state.changes.Lock()
	defer p.state.changes.Unlock()
	if p.replaced() {
		return errProviderReplaced
	}
	select {
	case p.gate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.gate }()
	// Lifecycle lock across the removal, as for a pause: no result commits
	// after the package is gone.
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	if err := p.host().uninstall(ctx, checksum, nil); err != nil {
		return err
	}
	p.state.moduleUnavailable = true
	for _, cancel := range p.state.calls {
		cancel(errProviderModuleUnavailable)
	}
	p.mu.Lock()
	if p.engine != nil {
		_ = p.engine.Close()
	}
	p.engine, p.pack = nil, nil
	p.mu.Unlock()
	return nil
}

func (p *genericProvider) cancelCalls(cause error) {
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	for _, cancel := range p.state.calls {
		cancel(cause)
	}
}

// installedGenericProviders composes, at startup, every installed package
// that no approved adapter owns.
func (c *catalog) installedGenericProviders(ctx context.Context) ([]*genericProvider, error) {
	if c.db == nil { // composition without storage: no installed package
		return nil, nil
	}
	rows, err := c.db.QueryContext(ctx, `SELECT id FROM provider_packages ORDER BY id`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	reserved := reservedProviderIDs()
	providers := []*genericProvider{}
	for _, id := range ids {
		if !reserved[id] && providerRegistrationID.MatchString(id) {
			providers = append(providers, newGenericProvider(c, id))
		}
	}
	return providers, nil
}
