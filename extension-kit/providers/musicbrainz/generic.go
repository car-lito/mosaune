package musicbrainz

import (
	_ "embed"
	"encoding/json"
	music "mosaune/extensionkit/capabilities/musiccatalog/v1"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"mosaune/extensionkit/configuration"
	discovery "mosaune/extensionkit/discovery/v1"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/transport"
)

// Official identity of the MusicBrainz slot (lot 2c, step 3). Signature
// (official keys) and module ownership (provider_modules) are checked by the
// host, not by these names.
const (
	ProviderID = "musicbrainz"
	ModuleID   = "mosaune.musicbrainz-provider"
)

//go:embed generic-transport.json
var genericTransportJSON []byte

// GenericTransport declares the package's sources. Unlike Transport (the
// frozen profile of the music-results component), the cover source declares
// its redirect origin (archive.org) and the subdomains its storage hosts use
// (*.archive.org), both covered by the network consent.
func GenericTransport() transport.Profile {
	var p transport.Profile
	if err := json.Unmarshal(genericTransportJSON, &p); err != nil {
		panic(err)
	}
	return p
}

// DiscoverySurface is the search and shelf surface of the current adapter.
func DiscoverySurface() discovery.Surface {
	return discovery.Surface{Version: 1,
		Search:  []discovery.Search{{Kind: "music", Label: "Musique", Placeholder: "Rechercher un album, un artiste, un morceau…", Similar: true}},
		Shelves: []discovery.Shelf{{ID: "upcoming", Kind: "music", Label: "Prochaines sorties de vos artistes", Selector: "contributors"}},
	}
}

// GenericManifest describes the MusicBrainz module for the generic adapter
// (metadata.v1, kind music): every MusicBrainz rule the host holds in Go is a
// declaration here or code in the module.
func GenericManifest(release string) packageformat.Manifest {
	profile := GenericTransport()
	surface := DiscoverySurface()
	return packageformat.Manifest{
		Schema: 1, Name: "MusicBrainz", Publisher: "Mosaune", MinCore: "0.0.122", Adapter: packageformat.GenericAdapter,
		Description: "Albums, éditions avec pistes, artistes, pochettes Cover Art Archive et portraits Wikimedia Commons. Programme indépendant du serveur Mosaune.",
		Provider: &packageformat.ProviderDeclaration{
			ID: ProviderID, Kinds: []string{"music"}, Website: "https://musicbrainz.org",
			Attribution:   "MusicBrainz / MetaBrainz — core data CC0; supplementary data CC BY-NC-SA 3.0. Cover Art Archive : droits des images détenus par leurs ayants droit.",
			DetailVersion: 2, Visuals: true, Music: []string{music.OpMatch, music.OpLink, music.OpProfile, music.OpArtists},
		},
		Descriptor: protocol.Descriptor{ID: ModuleID, Version: release,
			Capabilities: []string{packageformat.HealthCapability, music.Capability, visual.Capability},
			Services:     []protocol.ServiceRequirement{{Name: packageformat.HTTPService, Operations: []string{"get"}}}},
		// MusicBrainz needs no setting: an explicit empty form (#15).
		Settings:  configuration.Schema{Version: 1, Title: "MusicBrainz", Description: "Aucun réglage : MusicBrainz, Cover Art Archive et Wikimedia sont consultés sans clé."},
		Discovery: &surface, Transport: &profile,
	}
}
