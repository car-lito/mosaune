package main

import (
	"context"
	"errors"
	music "mosaune/extensionkit/capabilities/musiccatalog/v1"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/transport"
	"slices"
	"strings"
	"time"
)

// Music providers on the generic adapter (E3 lot 2c, owner decision of
// 4 December 2026, way A). A package serving the kind "music" answers the
// operations of metadata.music-catalog.v1; the host checks every query and
// result against the contract and the package's declarations, and owns
// provenance, image addresses, storage and permissions. Nothing here names a
// provider, a service or an identifier format.

// Each operation may read its source a few times (an edition, then its
// tracks or its group); the host bounds the module's requests.
const genericMusicBudget = 6

// genericMusicPhotoTimeout keeps a slow image source from failing a profile.
var genericMusicPhotoTimeout = 7 * time.Second

func servesMusic(m packageformat.Manifest) bool {
	return m.Provider != nil && len(m.Provider.Kinds) == 1 && m.Provider.Kinds[0] == "music"
}

func (p *genericProvider) musicProvider() bool {
	m, pack := p.manifest()
	return pack != nil && servesMusic(m)
}

// declaredMusic reports whether the package being called serves this query.
func declaredMusic(m packageformat.Manifest, op string, q music.Query) bool {
	if !servesMusic(m) {
		return false
	}
	switch op {
	case music.OpSearch, music.OpRelease:
		return true
	case music.OpMatch, music.OpLink, music.OpProfile, music.OpArtists:
		return slices.Contains(m.Provider.Music, op)
	case music.OpSimilar:
		if m.Discovery == nil {
			return false
		}
		search, ok := m.Discovery.ForSearch("music")
		return ok && search.Similar
	case music.OpShelf:
		if m.Discovery == nil {
			return false
		}
		shelf, ok := m.Discovery.ForShelf("music", q.Shelf)
		// An artist is given exactly for a shelf selected by contributors.
		return ok && (shelf.Selector == "contributors") == (q.ID != "")
	}
	return false
}

// music runs one operation and checks its result against the contract and
// the image declarations of the package that answered.
func (p *genericProvider) music(ctx context.Context, op string, q music.Query, adjust ...func(packageformat.Manifest, *music.Query) error) (music.Result, int, error) {
	var sent music.Query
	detailVersion := 0
	raw, err := p.call(ctx, music.Capability, op, func(t transport.Profile, pack packageformat.Package) (any, error) {
		// Adjusted from the declarations of the package actually called (#13).
		for _, a := range adjust {
			if err := a(pack.Manifest, &q); err != nil {
				return nil, err
			}
		}
		if !declaredMusic(pack.Manifest, op, q) {
			return nil, errGenericUndeclared
		}
		q.Language = t.Language
		if q.Validate(op) != nil {
			return nil, errors.New("Recherche musicale invalide pour ce fournisseur.")
		}
		sent, detailVersion = q, pack.Manifest.Provider.DetailVersion
		return q, nil
	}, genericMusicBudget)
	if err != nil {
		return music.Result{}, 0, err
	}
	invalid := errors.New("Réponse musicale du fournisseur invalide.")
	var result music.Result
	if protocol.DecodeOne(raw, &result) != nil || result.Validate(op, sent) != nil {
		return result, 0, invalid
	}
	for _, r := range result.Releases {
		if !p.validImage(r.ArtworkRef) {
			return result, 0, invalid
		}
	}
	if a := result.Artist; a != nil && !p.validImage(a.ArtworkRef) {
		return result, 0, invalid
	}
	return result, detailVersion, nil
}

func musicPeople(in []music.Person) []Contributor {
	out := []Contributor{}
	for _, x := range in {
		out = append(out, Contributor{ID: x.ID, Name: x.Name, Role: x.Role})
	}
	return out
}

// musicMetadata copies an edition field by field; provenance and image
// addresses are the host's.
func (p *genericProvider) musicMetadata(r music.Release, detailVersion int) Metadata {
	m := Metadata{Title: r.Title, Album: r.Title, Artist: r.Artist, AlbumArtist: r.AlbumArtist, Edition: r.Edition, Year: r.Year, ReleaseDate: r.ReleaseDate, ArtworkRef: r.ArtworkRef,
		Contributors: musicPeople(r.Contributors), Provider: p.id, ProviderID: r.ID, MatchState: "matched", DetailVersion: detailVersion,
		// The module’s own label and preview format, already validated.
		Presentation: r.Presentation}
	for _, t := range r.Tracks {
		m.Tracks = append(m.Tracks, CatalogTrack{ID: t.ID, Title: t.Title, Disc: t.Disc, Number: t.Number, Duration: t.Duration, Artists: musicPeople(t.Artists)})
	}
	return m
}

// musicPage lists editions without their tracks: a list item never claims
// the provider's detail version, only a full edition ("release") does, so a
// stored list item is completed when opened.
func (p *genericProvider) musicPage(r music.Result) DiscoveryPage {
	out := DiscoveryPage{Items: []Metadata{}, Page: r.Page, Pages: r.Pages}
	for _, release := range r.Releases {
		out.Items = append(out.Items, p.musicMetadata(release, 0))
	}
	return out
}

func (p *genericProvider) musicSearch(ctx context.Context, q MetadataQuery) ([]MetadataCandidate, error) {
	return providerResult(ctx, p, func(ctx context.Context) ([]MetadataCandidate, error) {
		r, _, err := p.music(ctx, music.OpSearch, music.Query{Text: q.Title, Page: 1})
		if err != nil {
			return nil, err
		}
		out := []MetadataCandidate{}
		for _, m := range r.Releases {
			overview := strings.Trim(m.Artist+" · "+m.Edition, " ·")
			out = append(out, MetadataCandidate{ID: m.ID, Title: m.Title, Year: m.Year, Overview: overview})
		}
		return out, nil
	})
}

func (p *genericProvider) musicDetails(ctx context.Context, id string) (Metadata, error) {
	return providerResult(ctx, p, func(ctx context.Context) (Metadata, error) {
		r, version, err := p.music(ctx, music.OpRelease, music.Query{ID: id, Page: 1})
		if err != nil {
			return Metadata{}, err
		}
		return p.musicMetadata(r.Releases[0], version), nil
	})
}

func (p *genericProvider) musicDiscover(ctx context.Context, q DiscoveryQuery) (DiscoveryPage, error) {
	return providerResult(ctx, p, func(ctx context.Context) (DiscoveryPage, error) {
		op, query := music.OpSearch, music.Query{Text: q.Query, Page: q.Page}
		if q.Seed != "" {
			op, query = music.OpSimilar, music.Query{ID: q.Seed, Page: q.Page}
		}
		r, _, err := p.music(ctx, op, query)
		if err != nil {
			return DiscoveryPage{}, err
		}
		return p.musicPage(r), nil
	})
}

// musicShelf: selector is the kind for a shelf selected by kind, the
// selected artist's identifier for a shelf selected by contributors. Its
// meaning comes from the shelf declaration of the package actually called,
// never from its value: "music" is also a valid artist identifier (#13).
func (p *genericProvider) musicShelf(ctx context.Context, shelf, selector string) (DiscoveryPage, error) {
	return providerResult(ctx, p, func(ctx context.Context) (DiscoveryPage, error) {
		q := music.Query{Shelf: shelf, Date: time.Now().UTC().Format("2006-01-02"), Page: 1}
		bySelection := func(m packageformat.Manifest, q *music.Query) error {
			if m.Discovery == nil {
				return errGenericUndeclared
			}
			declared, ok := m.Discovery.ForShelf("music", q.Shelf)
			switch {
			case !ok:
				return errGenericUndeclared
			case declared.Selector == "contributors":
				q.ID = selector
			case selector != "music":
				return errors.New("Sélection par type : aucun artiste attendu.")
			}
			return nil
		}
		r, _, err := p.music(ctx, music.OpShelf, q, bySelection)
		if err != nil {
			return DiscoveryPage{}, err
		}
		return p.musicPage(r), nil
	})
}

func (p *genericProvider) musicProfile(ctx context.Context, id string, page int) (PersonProfile, error) {
	return providerResult(ctx, p, func(ctx context.Context) (PersonProfile, error) {
		r, _, err := p.music(ctx, music.OpProfile, music.Query{ID: id, Page: page})
		if err != nil {
			return PersonProfile{}, err
		}
		a := r.Artist
		out := PersonProfile{ID: id, Name: a.Name, Detail: a.Detail, Page: r.Page, Pages: r.Pages, Works: []discoveryWork{}}
		for _, release := range r.Releases {
			out.Items = append(out.Items, ProfileItem{Kind: "music", Metadata: p.musicMetadata(release, 0)})
		}
		if a.ArtworkRef == "" {
			return out, nil
		}
		if !strings.HasPrefix(a.ArtworkRef, visual.Prefix) {
			out.Image = assetURL(p.id, a.ArtworkRef)
			return out, nil
		}
		// A credited photo: the image and its credit are resolved together,
		// kept together, and the profile points at that very image (#12). A
		// slow or missing photo leaves the profile usable, without image.
		photoCtx, cancel := context.WithTimeout(ctx, genericMusicPhotoTimeout)
		data, credit, err := p.runVisual(photoCtx, a.ArtworkRef)
		cancel()
		if cause := context.Cause(ctx); cause != nil {
			return PersonProfile{}, cause
		}
		if err != nil {
			return out, nil
		}
		imageID, err := p.pinVisual(ctx, a.ArtworkRef, data, credit)
		if cause := context.Cause(ctx); cause != nil {
			return PersonProfile{}, cause
		}
		if err != nil {
			return out, nil
		}
		out.Image = pinnedAssetURL(p.id, a.ArtworkRef, imageID)
		out.ImageCredit, out.ImageLicense, out.ImageSource = credit.Author, credit.License, credit.Page
		return out, nil
	})
}

// albumMatchModes lists the album matching paths the installed package
// serves (#11): an identifier always (release is mandatory), title and
// artist with "match", a link with "link". None for a video package.
func (p *genericProvider) albumMatchModes() []string {
	m, pack := p.manifest()
	if pack == nil || !servesMusic(m) {
		return nil
	}
	modes := []string{albumMatchByID}
	if slices.Contains(m.Provider.Music, music.OpMatch) {
		modes = append([]string{albumMatchByTitle}, modes...)
	}
	if slices.Contains(m.Provider.Music, music.OpLink) {
		modes = append(modes, albumMatchByLink)
	}
	return modes
}

// offersArtistResolution reports a declared "artists" operation (#11).
func (p *genericProvider) offersArtistResolution() bool {
	m, pack := p.manifest()
	return pack != nil && servesMusic(m) && slices.Contains(m.Provider.Music, music.OpArtists)
}

// MatchAlbums searches editions by title and artist, or reads one edition
// from an identifier or, when declared, from a link the module recognises.
func (p *genericProvider) MatchAlbums(ctx context.Context, _ string, q AlbumMatchQuery) (AlbumMatchResult, error) {
	if !p.musicProvider() {
		return AlbumMatchResult{}, errGenericUndeclared
	}
	return providerResult(ctx, p, func(ctx context.Context) (AlbumMatchResult, error) {
		if q.ID == "" {
			r, _, err := p.music(ctx, music.OpMatch, music.Query{Title: q.Title, Artist: q.Artist, Page: q.Page})
			if err != nil {
				return AlbumMatchResult{}, err
			}
			return AlbumMatchResult{Page: p.musicPage(r)}, nil
		}
		id := q.ID
		if !music.ID.MatchString(id) {
			m, _ := p.manifest()
			if !slices.Contains(m.Provider.Music, music.OpLink) {
				return AlbumMatchResult{}, errAlbumMatchInput
			}
			link, _, err := p.music(ctx, music.OpLink, music.Query{Link: id, Page: 1})
			if err != nil {
				return AlbumMatchResult{}, errAlbumMatchInput
			}
			id = link.ID
		}
		r, version, err := p.music(ctx, music.OpRelease, music.Query{ID: id, Page: 1})
		if err != nil {
			return AlbumMatchResult{}, err
		}
		page := DiscoveryPage{Page: 1, Pages: 1, Items: []Metadata{p.musicMetadata(r.Releases[0], version)}}
		return AlbumMatchResult{Page: page, Detailed: true}, nil
	})
}

// ResolveArtist identifies artists by name, when the package declares it.
func (p *genericProvider) ResolveArtist(ctx context.Context, name string) ([]Contributor, error) {
	return providerResult(ctx, p, func(ctx context.Context) ([]Contributor, error) {
		r, _, err := p.music(ctx, music.OpArtists, music.Query{Text: name, Page: 1})
		if err != nil {
			return nil, err
		}
		return musicPeople(r.Artists), nil
	})
}
