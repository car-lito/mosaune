// Package tmdb describes the signed TMDB provider package. The installer
// does not accept arbitrary executable packages yet.
package tmdb

import (
	_ "embed"
	"encoding/json"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	video "mosaune/extensionkit/capabilities/video/v1"
	catalog "mosaune/extensionkit/capabilities/videocatalog/v1"
	"mosaune/extensionkit/configuration"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/transport"
)

//go:embed settings.json
var settingsJSON []byte

//go:embed transport.json
var transportJSON []byte

func Transport() transport.Profile {
	var p transport.Profile
	if json.Unmarshal(transportJSON, &p) != nil {
		panic("invalid transport")
	}
	return p
}

//go:embed transport-settings.json
var transportSettingsJSON []byte

func TransportSettings() configuration.Schema {
	var s configuration.Schema
	if e := json.Unmarshal(transportSettingsJSON, &s); e != nil {
		panic(e)
	}
	if e := s.Validate(); e != nil {
		panic(e)
	}
	return s
}

func Settings() configuration.Schema {
	var schema configuration.Schema
	if err := json.Unmarshal(settingsJSON, &schema); err != nil {
		panic(err)
	}
	if err := schema.Validate(); err != nil {
		panic(err)
	}
	return schema
}

//go:embed identifiers.json
var identifiersJSON []byte

func Identifiers() []metadata.IdentifierRoute {
	var routes []metadata.IdentifierRoute
	if json.Unmarshal(identifiersJSON, &routes) != nil {
		panic("invalid identifier routes")
	}
	return routes
}

// GenericManifest describes the TMDB module for the generic adapter
// (metadata.v1, E3 lot 2b): every TMDB rule the host used to hold in Go is a
// declaration here. Its official identity (provider tmdb, module
// mosaune.tmdb-search) is accepted only through the controlled official
// migration; tests install it under an isolated identity.
func GenericManifest(release string) packageformat.Manifest {
	profile := Transport()
	surface := DiscoverySurface()
	return packageformat.Manifest{
		Schema: 1, Name: "TMDB", Publisher: "Mosaune", MinCore: "0.0.110", Adapter: packageformat.GenericAdapter,
		Description: "Recherche, fiches, découverte, profils et affiches alternatives de films et séries. Programme indépendant du serveur Mosaune.",
		Provider: &packageformat.ProviderDeclaration{
			ID: "tmdb", Kinds: []string{"films", "series"}, Website: "https://www.themoviedb.org",
			Attribution:     "This product uses the TMDB API but is not endorsed or certified by TMDB.",
			AttributionLogo: "/tmdb-logo.svg", DetailVersion: 2, Images: "images", Catalogue: []string{"profile", "posters"},
			Videos: &packageformat.VideoLinks{Watch: "https://www.youtube.com/watch?v=", Ref: "yt", Thumbnails: "trailers", ThumbnailPath: "/{key}/hqdefault.jpg"},
		},
		Descriptor: protocol.Descriptor{ID: "mosaune.tmdb-search", Version: release,
			Capabilities: []string{packageformat.HealthCapability, metadata.SearchCapability, video.DetailsCapability, catalog.Capability},
			Services:     []protocol.ServiceRequirement{{Name: packageformat.HTTPService, Operations: []string{"get"}}}},
		Discovery: &surface, Identifiers: Identifiers(), Settings: TransportSettings(), Transport: &profile,
	}
}

// Descriptor is the module of the signed tmdb.v1 releases (0.4.0–0.8.0), run
// by the host's TMDB adapter until the official migration.
func Descriptor() protocol.Descriptor {
	return protocol.Descriptor{ID: "mosaune.tmdb-search", Version: "0.5.0", Capabilities: []string{metadata.SearchCapability, video.DetailsCapability, catalog.Capability, packageformat.HealthCapability}, Services: []protocol.ServiceRequirement{{Name: "tmdb.api.v1", Operations: []string{"get"}}}}
}
