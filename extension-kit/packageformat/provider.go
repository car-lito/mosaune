package packageformat

import (
	"errors"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	musiccatalog "mosaune/extensionkit/capabilities/musiccatalog/v1"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// GenericAdapter is the profile run by the host's generic metadata adapter
// (E3 lot 2): the host executes the package's declarations and never contains
// code for the provider itself.
const GenericAdapter = "metadata.v1"

// HTTPService is the only host service of the generic adapter: a bounded GET
// on a source declared by the package's transport profile.
const HTTPService = "metadata.http.v1"

const (
	searchCapability  = "metadata.search.v1"
	detailsCapability = "metadata.video-details.v1"
	catalogCapability = "metadata.video-catalog.v1"
	genericMinCore    = "0.0.105"
	// Discovery, identifiers, catalogue operations and video links (E3 lot 2b).
	genericCatalogueMinCore = "0.0.108"
	// Detail format version and attribution logo (E3 lot 2b, TMDB port).
	genericPresentationMinCore = "0.0.110"
	// Redirect origins declared per transport source (E3 lot 2c).
	genericRedirectsMinCore = "0.0.115"
	// Redirect domains (subdomains reached by redirect), E3 lot 2c.
	genericRedirectDomainsMinCore = "0.0.120"
	// Settings declared explicitly without fields, E3 lot 2c.
	genericNoSettingsMinCore = "0.0.120"
	// Multi-step image workflow (E3 lot 2c).
	genericVisualsMinCore = "0.0.116"
	visualCapability      = "metadata.visual.v1"
	// Music providers (E3 lot 2c).
	genericMusicMinCore = "0.0.117"
)

// AttributionLogo is the grammar of a declared attribution logo: a root file
// served by Mosaune itself (svg or png), never an outside address.
var AttributionLogo = regexp.MustCompile(`^/[a-z0-9][a-z0-9-]{0,60}\.(?:svg|png)$`)

// ProviderDeclaration names the provider a generic package serves and what
// the host may expose. It is signed with the rest of the manifest.
type ProviderDeclaration struct {
	ID          string   `json:"id"`
	Kinds       []string `json:"kinds"`
	Website     string   `json:"website,omitempty"`
	Attribution string   `json:"attribution,omitempty"`
	// Images is the transport source (format image) that image references
	// returned by the module are resolved against; empty means no images.
	Images string `json:"images,omitempty"`
	// Catalogue lists the metadata.video-catalog.v1 operations served beyond
	// the discovery declaration: "profile" (people) and "posters". Discovery
	// searches and shelves are declared by Manifest.Discovery.
	Catalogue []string `json:"catalogue,omitempty"`
	// Videos declares the only external video links (trailers) the module may
	// return; none without it.
	Videos *VideoLinks `json:"videos,omitempty"`
	// DetailVersion is the provider's detail format: stored details of an
	// older version are fetched again when shown. 0 means unversioned.
	DetailVersion int `json:"detailVersion,omitempty"`
	// AttributionLogo is a logo the provider's terms require next to its
	// attribution, served by Mosaune (AttributionLogo grammar).
	AttributionLogo string `json:"attributionLogo,omitempty"`
	// Visuals declares the common multi-step image workflow
	// (metadata.visual.v1): image references "visual:…" are resolved by the
	// module step by step, on declared sources, within the host's bounds.
	Visuals bool `json:"visuals,omitempty"`
	// Music lists the metadata.music-catalog.v1 operations served beyond
	// search and release (musiccatalog.Declarable). Only for a package that
	// serves the single kind "music".
	Music []string `json:"music,omitempty"`
}

// VideoLinks fixes the form of external video links. A link is Watch followed
// by a key (VideoKey grammar); its thumbnail reference is Ref + ":" + key,
// fetched by the host on the Thumbnails image source at ThumbnailPath with
// {key} replaced. The module chooses the key, never the address.
type VideoLinks struct {
	Watch         string `json:"watch"`
	Ref           string `json:"ref"`
	Thumbnails    string `json:"thumbnails,omitempty"`
	ThumbnailPath string `json:"thumbnailPath,omitempty"`
}

// VideoKey is the grammar of a video key, fixed by the host.
var VideoKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var (
	providerID    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	videoRef      = regexp.MustCompile(`^[a-z]{2,16}$`)
	thumbnailPath = regexp.MustCompile(`^/[A-Za-z0-9_./{}-]{1,200}$`)
)

func (v VideoLinks) validate(m Manifest) error {
	invalid := errIncompatible
	u, e := url.Parse(v.Watch)
	if e != nil || len(v.Watch) > 200 || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || strings.Contains(v.Watch, "#") || !videoRef.MatchString(v.Ref) {
		return invalid
	}
	// The key may only fill a path segment (watch ends with "/", no query) or
	// a query value (watch ends with "="). Anything else is ambiguous: with
	// "https://host" a key would extend the host name itself.
	pathSlot := u.RawQuery == "" && !u.ForceQuery && strings.HasSuffix(u.Path, "/") && strings.HasSuffix(v.Watch, "/")
	querySlot := u.RawQuery != "" && strings.HasSuffix(v.Watch, "=")
	if !pathSlot && !querySlot {
		return invalid
	}
	if v.Thumbnails == "" {
		if v.ThumbnailPath != "" {
			return invalid
		}
		return nil
	}
	if !thumbnailPath.MatchString(v.ThumbnailPath) || strings.Count(v.ThumbnailPath, "{key}") != 1 || strings.ContainsAny(strings.Replace(v.ThumbnailPath, "{key}", "k", 1), "{}") || strings.Contains(v.ThumbnailPath, "..") || strings.Contains(v.ThumbnailPath, "//") {
		return invalid
	}
	source, e := m.Transport.Source(v.Thumbnails)
	if e != nil || source.Format != "image" || source.Auth != "" {
		return invalid
	}
	return nil
}

// ValidateGeneric is the Validator of the generic adapter. It only narrows the
// common format: films and series through metadata.search.v1 and
// metadata.video-details.v1, no dependencies, and network access only through
// HTTPService on declared sources.
func ValidateGeneric(m Manifest, core string) error { return validateGeneric(m, core, "", "") }

// ValidateOfficialGeneric is the generic profile for one official provider
// slot: the same rules, with the provider and module identities pinned. It is
// the only way a mosaune.* module passes the generic rules, and only for that
// exact identity. Signature and module ownership are checked by the caller
// (official keys, provider_modules); this profile proves neither.
func ValidateOfficialGeneric(provider, module string) Validator {
	return func(m Manifest, core string) error {
		if provider == "" || !strings.HasPrefix(module, "mosaune.") {
			return errIncompatible
		}
		return validateGeneric(m, core, provider, module)
	}
}

func validateGeneric(m Manifest, core, officialProvider, officialModule string) error {
	invalid := errIncompatible
	p := m.Provider
	if m.Adapter != GenericAdapter || p == nil || !semver.MatchString(m.MinCore) || Compare(m.MinCore, genericMinCore) < 0 || !providerID.MatchString(p.ID) || len(p.Attribution) > 300 || len(p.Website) > 200 {
		return invalid
	}
	// Declarations added in 0.0.108 require a core that executes them: an older
	// core would show the package without its declared functions.
	extended := len(m.Identifiers) != 0 || m.Discovery != nil || len(p.Catalogue) != 0 || p.Videos != nil
	if extended && Compare(m.MinCore, genericCatalogueMinCore) < 0 {
		return errors.New("Ce paquet déclare des fonctions qui demandent Mosaune 0.0.108 ou plus récent.")
	}
	if p.DetailVersion != 0 || p.AttributionLogo != "" {
		if Compare(m.MinCore, genericPresentationMinCore) < 0 {
			return errors.New("Ce paquet déclare une présentation qui demande Mosaune 0.0.110 ou plus récent.")
		}
		if p.DetailVersion < 0 || p.DetailVersion > 1000 || (p.AttributionLogo != "" && !AttributionLogo.MatchString(p.AttributionLogo)) {
			return invalid
		}
	}
	if m.Transport != nil {
		for _, s := range m.Transport.Sources {
			if len(s.Redirects) != 0 && Compare(m.MinCore, genericRedirectsMinCore) < 0 {
				return errors.New("Ce paquet déclare des redirections qui demandent Mosaune 0.0.115 ou plus récent.")
			}
			if len(s.RedirectDomains) != 0 && Compare(m.MinCore, genericRedirectDomainsMinCore) < 0 {
				return errors.New("Ce paquet déclare des sous-domaines de redirection qui demandent Mosaune 0.0.120 ou plus récent.")
			}
		}
	}
	// Older cores refuse a schema without fields: the package says so itself.
	if len(m.Settings.Fields) == 0 && Compare(m.MinCore, genericNoSettingsMinCore) < 0 {
		return errors.New("Ce paquet sans réglage demande Mosaune 0.0.120 ou plus récent.")
	}
	if p.Visuals && (Compare(m.MinCore, genericVisualsMinCore) < 0 || m.Transport == nil) {
		return errors.New("Ce paquet déclare des images en plusieurs étapes qui demandent Mosaune 0.0.116 ou plus récent.")
	}
	if p.Website != "" {
		u, e := url.Parse(p.Website)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return invalid
		}
	}
	if len(p.Kinds) < 1 || len(p.Kinds) > 2 {
		return invalid
	}
	// A music provider serves music only, through metadata.music-catalog.v1.
	music := len(p.Kinds) == 1 && p.Kinds[0] == "music"
	kinds := map[string]bool{}
	for _, k := range p.Kinds {
		if (k != "films" && k != "series" && !music) || kinds[k] {
			return invalid
		}
		kinds[k] = true
	}
	if music {
		if Compare(m.MinCore, genericMusicMinCore) < 0 {
			return errors.New("Ce paquet musical demande Mosaune 0.0.117 ou plus récent.")
		}
		if len(p.Catalogue) != 0 || p.Videos != nil || len(m.Identifiers) != 0 {
			return invalid
		}
		declared := map[string]bool{}
		for _, op := range p.Music {
			if !slices.Contains(musiccatalog.Declarable, op) || declared[op] {
				return invalid
			}
			declared[op] = true
		}
	} else if len(p.Music) != 0 {
		return invalid
	}
	d := m.Descriptor
	// The mosaune.* namespace belongs to official modules (as for local imports).
	if officialProvider != "" {
		if p.ID != officialProvider || d.ID != officialModule {
			return errors.New("Ce paquet officiel est destiné à un autre fournisseur ou module.")
		}
	} else if strings.HasPrefix(d.ID, "mosaune.") {
		return errors.New("L’identifiant de module mosaune.* est réservé aux modules officiels.")
	}
	// The catalogue capability is declared exactly when something uses it.
	catalogue := !music && (m.Discovery != nil || len(p.Catalogue) != 0)
	expected := 3
	if music {
		expected = 2
	}
	if catalogue {
		expected++
	}
	if p.Visuals {
		expected++
	}
	if len(d.Dependencies) != 0 || len(d.Capabilities) != expected {
		return invalid
	}
	caps := map[string]bool{}
	for _, c := range d.Capabilities {
		caps[c] = true
	}
	if !caps[HealthCapability] || p.Visuals != caps[visualCapability] {
		return invalid
	}
	if music && !caps[musiccatalog.Capability] || !music && (!caps[searchCapability] || !caps[detailsCapability] || catalogue != caps[catalogCapability]) {
		return invalid
	}
	operations := map[string]bool{}
	for _, op := range p.Catalogue {
		if (op != "profile" && op != "posters") || operations[op] {
			return invalid
		}
		operations[op] = true
	}
	if m.Discovery != nil {
		if m.Discovery.Validate(p.Kinds) != nil {
			return invalid
		}
		// Video shelves are selected by kind; a music shelf may also depend on
		// a selected artist (contributors).
		for _, shelf := range m.Discovery.Shelves {
			if shelf.Selector != "kind" && !(music && shelf.Selector == "contributors") {
				return invalid
			}
		}
	}
	if len(m.Identifiers) != 0 {
		if metadata.ValidateIdentifierRoutes(m.Identifiers, m.Transport) != nil {
			return invalid
		}
		for _, r := range m.Identifiers {
			if !kinds[r.Kind] {
				return invalid
			}
		}
	}
	switch len(d.Services) {
	case 0:
		// A module without network declares no transport and no images.
		if m.Transport != nil || p.Images != "" {
			return invalid
		}
	case 1:
		s := d.Services[0]
		if s.Name != HTTPService || len(s.Operations) != 1 || s.Operations[0] != "get" || m.Transport == nil {
			return invalid
		}
		jsonSources := 0
		for _, source := range m.Transport.Sources {
			if source.Format == "json" {
				jsonSources++
			}
		}
		if jsonSources == 0 {
			return invalid
		}
	default:
		return invalid
	}
	if p.Images != "" {
		source, e := m.Transport.Source(p.Images)
		if e != nil || source.Format != "image" || source.Auth != "" {
			return invalid
		}
	}
	if p.Videos != nil && (m.Transport == nil && p.Videos.Thumbnails != "" || p.Videos.validate(m) != nil) {
		return invalid
	}
	return nil
}
