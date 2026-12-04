// Package musiccatalog is the music contract of the generic provider adapter
// (metadata.music-catalog.v1, E3 lot 2c). A provider package serves music
// editions with their tracks, album matching, artist profiles and artist
// identification through these operations. Nothing in it names a provider,
// a service or an identifier format: identifiers are the provider's own,
// image references are checked by the host against the package's
// declarations.
package musiccatalog

import (
	"errors"
	presentation "mosaune/extensionkit/presentation/v1"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const Capability = "metadata.music-catalog.v1"

// Operations. "search" and "release" are always served; the others are
// declared by the package (provider.music) or by its discovery surface
// ("similar" for a search declared similar, "shelf" for declared shelves).
const (
	OpSearch  = "search"
	OpRelease = "release"
	OpMatch   = "match"
	OpLink    = "link"
	OpSimilar = "similar"
	OpShelf   = "shelf"
	OpProfile = "profile"
	OpArtists = "artists"
)

// Declarable lists the operations a package may declare in provider.music.
var Declarable = []string{OpMatch, OpLink, OpProfile, OpArtists}

// ID is the grammar of a provider identifier (edition, artist, track).
var ID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// Query is the user's intent, never a request to a service.
type Query struct {
	Text     string `json:"text,omitempty"`
	Title    string `json:"title,omitempty"`
	Artist   string `json:"artist,omitempty"`
	ID       string `json:"id,omitempty"`
	Link     string `json:"link,omitempty"`
	Shelf    string `json:"shelf,omitempty"`
	Date     string `json:"date,omitempty"`
	Language string `json:"language"`
	Page     int    `json:"page"`
}

func text(s string, n int) bool {
	return len(s) <= n && utf8.ValidString(s) && !strings.ContainsAny(s, "\x00\r\n")
}

// Validate checks that the query carries exactly what the operation uses.
func (q Query) Validate(op string) error {
	bad := errors.New("invalid music catalogue query")
	if !text(q.Text, 250) || !text(q.Title, 250) || !text(q.Artist, 250) || len(q.Link) > 500 || !text(q.Link, 500) || !text(q.Language, 35) || q.Language == "" || q.Page < 1 || q.Page > 50 || q.ID != "" && !ID.MatchString(q.ID) || q.Shelf != "" && !ID.MatchString(q.Shelf) {
		return bad
	}
	empty := func(fields ...string) bool {
		for _, f := range fields {
			if f != "" {
				return false
			}
		}
		return true
	}
	switch op {
	case OpSearch:
		if strings.TrimSpace(q.Text) == "" || !empty(q.Title, q.Artist, q.ID, q.Link, q.Shelf, q.Date) {
			return bad
		}
	case OpMatch:
		if len(strings.TrimSpace(q.Title)) < 2 || !empty(q.Text, q.ID, q.Link, q.Shelf, q.Date) {
			return bad
		}
	case OpRelease:
		if q.ID == "" || q.Page != 1 || !empty(q.Text, q.Title, q.Artist, q.Link, q.Shelf, q.Date) {
			return bad
		}
	case OpLink:
		if q.Link == "" || q.Page != 1 || !empty(q.Text, q.Title, q.Artist, q.ID, q.Shelf, q.Date) {
			return bad
		}
	case OpSimilar, OpProfile:
		if q.ID == "" || !empty(q.Text, q.Title, q.Artist, q.Link, q.Shelf, q.Date) {
			return bad
		}
	case OpShelf:
		// ID is the selected artist for a shelf selected by contributors.
		if _, e := time.Parse("2006-01-02", q.Date); e != nil || q.Shelf == "" || q.Page != 1 || !empty(q.Text, q.Title, q.Artist, q.Link) {
			return bad
		}
	case OpArtists:
		if len(strings.TrimSpace(q.Text)) < 2 || q.Page != 1 || !empty(q.Title, q.Artist, q.ID, q.Link, q.Shelf, q.Date) {
			return bad
		}
	default:
		return bad
	}
	return nil
}

type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

type Track struct {
	ID       string   `json:"id,omitempty"`
	Title    string   `json:"title"`
	Disc     int      `json:"disc"`
	Number   int      `json:"number"`
	Duration int      `json:"duration"`
	Artists  []Person `json:"artists,omitempty"`
}

// Release is one edition. Tracks are only returned by "release".
type Release struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Artist       string   `json:"artist,omitempty"`
	AlbumArtist  string   `json:"albumArtist,omitempty"`
	Edition      string   `json:"edition,omitempty"`
	Year         int      `json:"year,omitempty"`
	ReleaseDate  string   `json:"releaseDate,omitempty"`
	ArtworkRef   string   `json:"artworkRef,omitempty"`
	Contributors []Person `json:"contributors,omitempty"`
	Tracks       []Track  `json:"tracks,omitempty"`
	// Presentation is the module's own label, keywords and preview format
	// (Album, Single, EP…): the core holds no list of release types. Cores
	// before 0.0.120 refuse a result carrying it.
	Presentation *presentation.Result `json:"presentation,omitempty"`
}

// Artist is the subject of a profile.
type Artist struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Detail     string `json:"detail,omitempty"`
	ArtworkRef string `json:"artworkRef,omitempty"`
}

type Result struct {
	Releases []Release `json:"releases,omitempty"`
	Artist   *Artist   `json:"artist,omitempty"`
	Artists  []Person  `json:"artists,omitempty"`
	ID       string    `json:"id,omitempty"`
	Page     int       `json:"page"`
	Pages    int       `json:"pages"`
}

func people(ps []Person, max int) bool {
	if len(ps) > max {
		return false
	}
	for _, p := range ps {
		if !ID.MatchString(p.ID) || strings.TrimSpace(p.Name) == "" || !text(p.Name, 300) || !text(p.Role, 300) {
			return false
		}
	}
	return true
}

// Validate checks the result against the query it answers.
func (r Result) Validate(op string, q Query) error {
	bad := errors.New("invalid music catalogue result")
	if q.Validate(op) != nil || r.Page != q.Page || r.Pages < r.Page || r.Pages > 50 || len(r.Releases) > 20 {
		return bad
	}
	list := op == OpSearch || op == OpMatch || op == OpSimilar || op == OpShelf || op == OpProfile
	switch {
	case op == OpRelease && (len(r.Releases) != 1 || r.Releases[0].ID != q.ID),
		op == OpLink && (!ID.MatchString(r.ID) || len(r.Releases) != 0),
		op != OpLink && r.ID != "",
		op == OpProfile && (r.Artist == nil || r.Artist.ID != q.ID),
		op != OpProfile && r.Artist != nil,
		op == OpArtists && len(r.Releases) != 0,
		op != OpArtists && len(r.Artists) != 0,
		!list && r.Pages != 1,
		op == OpShelf && r.Pages != 1:
		return bad
	}
	if !people(r.Artists, 30) {
		return bad
	}
	if a := r.Artist; a != nil && (strings.TrimSpace(a.Name) == "" || !text(a.Name, 300) || !text(a.Detail, 600) || !text(a.ArtworkRef, 300)) {
		return bad
	}
	seen := map[string]bool{}
	for _, m := range r.Releases {
		if !ID.MatchString(m.ID) || seen[m.ID] || strings.TrimSpace(m.Title) == "" || !text(m.Title, 500) || !text(m.Artist, 500) || !text(m.AlbumArtist, 500) || !text(m.Edition, 500) || !text(m.ReleaseDate, 40) || !text(m.ArtworkRef, 300) || m.Year < 0 || m.Year > 9999 || !people(m.Contributors, 30) || len(m.Tracks) > 200 || op != OpRelease && len(m.Tracks) != 0 || m.Presentation.Validate() != nil {
			return bad
		}
		seen[m.ID] = true
		for _, t := range m.Tracks {
			if t.ID != "" && !ID.MatchString(t.ID) || strings.TrimSpace(t.Title) == "" || !text(t.Title, 500) || t.Disc < 0 || t.Disc > 999 || t.Number < 0 || t.Number > 9999 || t.Duration < 0 || t.Duration > 604800 || !people(t.Artists, 30) {
				return bad
			}
		}
	}
	return nil
}
