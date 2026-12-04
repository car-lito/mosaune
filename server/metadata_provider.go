package main

import (
	"context"
	discovery "mosaune/extensionkit/discovery/v1"
	presentation "mosaune/extensionkit/presentation/v1"
	"strings"
)

// MetadataProvider is the version 1, built-in provider contract. The host owns
// credentials, persistence, matching policy and manual choices. A future plugin
// process can implement this contract over RPC without exposing catalog internals.
// In-process providers are trusted code, NOT a sandbox for downloaded extensions.
type MetadataProvider interface {
	Info() ProviderInfo
	Search(context.Context, string, MetadataQuery) ([]MetadataCandidate, error)
	Details(context.Context, string, MetadataSelection) (Metadata, error)
	Artwork(context.Context, string, string) ([]byte, error)
}

type ProviderInfo struct {
	ImageReferences bool `json:"imageReferences"`
	AlbumMatches    bool `json:"albumMatches"`
	// AlbumMatchModes: "title", "id", "link" (only the paths offered).
	AlbumMatchModes    []string           `json:"albumMatchModes,omitempty"`
	Profiles           bool               `json:"profiles"`
	ResolveArtists     bool               `json:"resolveArtists"`
	Available          bool               `json:"available"`
	Catalogue          *discovery.Surface `json:"catalogue,omitempty"`
	Enabled            bool               `json:"enabled"`
	Discovery          bool               `json:"discovery"`
	ID                 string             `json:"id"`
	Name               string             `json:"name"`
	ContractVersion    int                `json:"contractVersion"`
	Kinds              []string           `json:"kinds"`
	Configured         bool               `json:"configured"`
	RequiresCredential bool               `json:"requiresCredential"`
	// Settings form declared by the provider's own adapter or package. The web
	// client renders it generically; it never hard-codes provider forms.
	ConfigurationOwner string   `json:"configurationOwner,omitempty"`
	NetworkHosts       []string `json:"networkHosts"`
	Attribution        string   `json:"attribution"`
	// AttributionLogo is a logo the provider's terms require next to its
	// attribution: a file served by Mosaune itself (see validAttributionLogo).
	AttributionLogo string `json:"attributionLogo,omitempty"`
	Website         string `json:"website"`
	// DetailVersion is the provider's current detail format. Stored work
	// details with an older Metadata.DetailVersion are fetched again when the
	// work is opened; 0 means details never need a format refresh.
	DetailVersion int `json:"detailVersion,omitempty"`
}

// validAttributionLogo accepts only a same-origin root file (svg or png), never
// an external address, so showing it adds no network request.
func validAttributionLogo(path string) bool {
	if len(path) < 6 || len(path) > 80 || path[0] != '/' {
		return false
	}
	name := path[1:]
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return false
		}
	}
	return (strings.HasSuffix(name, ".svg") || strings.HasSuffix(name, ".png")) && !strings.HasPrefix(name, ".") && !strings.Contains(name, "..")
}

type MetadataQuery struct {
	Kind  string
	Title string
	Year  int
}
type MetadataSelection struct {
	Kind    string
	ID      string
	Season  int
	Episode int
}
type MetadataCandidate struct {
	Presentation  *presentation.Result `json:"presentation,omitempty"`
	ID            string               `json:"id"`
	Title         string               `json:"title"`
	OriginalTitle string               `json:"originalTitle"`
	Year          int                  `json:"year"`
	Overview      string               `json:"overview"`
}
type Contributor struct {
	Image string `json:"image,omitempty"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
}
type CatalogTrack struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Disc     int           `json:"disc"`
	Number   int           `json:"number"`
	Duration int           `json:"duration"`
	Artists  []Contributor `json:"artists,omitempty"`
}
type Trailer struct {
	Thumbnail string `json:"thumbnail,omitempty"`
	Language  string `json:"language,omitempty"`
	Name      string `json:"name"`
	URL       string `json:"url"`
}
type SeasonInfo struct {
	Number   int    `json:"number"`
	Name     string `json:"name"`
	Image    string `json:"image,omitempty"`
	Episodes int    `json:"episodes"`
}
type Metadata struct {
	Presentation  *presentation.Result `json:"presentation,omitempty"`
	DetailVersion int                  `json:"detailVersion,omitempty"`
	Seasons       []SeasonInfo         `json:"seasons,omitempty"`
	Runtime       int                  `json:"runtime,omitempty"`
	ReleaseDate   string               `json:"releaseDate,omitempty"`
	Tagline       string               `json:"tagline,omitempty"`
	Rating        float64              `json:"rating,omitempty"`
	VoteCount     int                  `json:"voteCount,omitempty"`
	Status        string               `json:"status,omitempty"`
	Countries     []string             `json:"countries,omitempty"`
	Languages     []string             `json:"languages,omitempty"`
	Contributors  []Contributor        `json:"contributors,omitempty"`
	Trailers      []Trailer            `json:"trailers,omitempty"`
	Tracks        []CatalogTrack       `json:"tracks,omitempty"`
	Edition       string               `json:"edition,omitempty"`

	Title       string            `json:"title"`
	Series      string            `json:"series,omitempty"`
	Season      int               `json:"season,omitempty"`
	Episode     int               `json:"episode,omitempty"`
	EpisodeEnd  int               `json:"episodeEnd,omitempty"`
	Artist      string            `json:"artist,omitempty"`
	Album       string            `json:"album,omitempty"`
	AlbumArtist string            `json:"albumArtist,omitempty"`
	Track       int               `json:"track,omitempty"`
	Disc        int               `json:"disc,omitempty"`
	Year        int               `json:"year,omitempty"`
	Overview    string            `json:"overview,omitempty"`
	Cast        []string          `json:"cast,omitempty"`
	Genres      []string          `json:"genres,omitempty"`
	ImageID     string            `json:"imageId,omitempty"`
	ArtworkRef  string            `json:"-"`
	Provider    string            `json:"provider"`
	ProviderID  string            `json:"providerId,omitempty"`
	MatchState  string            `json:"matchState"`
	Manual      bool              `json:"manual,omitempty"`
	Origins     map[string]string `json:"origins,omitempty"`
	// Decision of the file's recognition module (media.recognition.v2). Nil:
	// no decision declared (version 1 module or record not yet re-recognized).
	Recognition *workDecision `json:"recognition,omitempty"`
}

func supportsProvider(p MetadataProvider, kind string) bool {
	for _, k := range p.Info().Kinds {
		if kind == k {
			return true
		}
	}
	return false
}
