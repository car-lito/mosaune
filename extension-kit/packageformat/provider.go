package packageformat

import (
	"errors"
	"net/url"
	"regexp"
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
	genericMinCore    = "0.0.105"
)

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
}

var providerID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// ValidateGeneric is the Validator of the generic adapter. It only narrows the
// common format: films and series through metadata.search.v1 and
// metadata.video-details.v1, no dependencies, and network access only through
// HTTPService on declared sources.
func ValidateGeneric(m Manifest, core string) error {
	invalid := errIncompatible
	p := m.Provider
	if m.Adapter != GenericAdapter || p == nil || !semver.MatchString(m.MinCore) || Compare(m.MinCore, genericMinCore) < 0 || !providerID.MatchString(p.ID) || len(p.Attribution) > 300 || len(p.Website) > 200 {
		return invalid
	}
	if len(m.Identifiers) != 0 || m.Discovery != nil {
		return errors.New("Ce paquet déclare des fonctions que l’adaptateur générique ne prend pas encore en charge.")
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
	kinds := map[string]bool{}
	for _, k := range p.Kinds {
		if (k != "films" && k != "series") || kinds[k] {
			return invalid
		}
		kinds[k] = true
	}
	d := m.Descriptor
	// The mosaune.* namespace belongs to official modules (as for local imports).
	if strings.HasPrefix(d.ID, "mosaune.") {
		return errors.New("L’identifiant de module mosaune.* est réservé aux modules officiels.")
	}
	if len(d.Dependencies) != 0 || len(d.Capabilities) != 3 {
		return invalid
	}
	caps := map[string]bool{}
	for _, c := range d.Capabilities {
		caps[c] = true
	}
	if !caps[HealthCapability] || !caps[searchCapability] || !caps[detailsCapability] {
		return invalid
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
	return nil
}
