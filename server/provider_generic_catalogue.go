package main

import (
	"context"
	"errors"
	"fmt"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	videocatalog "mosaune/extensionkit/capabilities/videocatalog/v1"
	discovery "mosaune/extensionkit/discovery/v1"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/transport"
	"slices"
	"strings"
)

// Declared catalogue functions of the generic adapter (E3 lot 2b): discovery
// searches and shelves (Manifest.Discovery), people and posters
// (ProviderDeclaration.Catalogue), all through metadata.video-catalog.v1, and
// identifier routes (Manifest.Identifiers) resolved by the host. Each call is
// checked against the package being called, not an earlier snapshot.

const genericCatalogueBudget = 1

var errGenericUndeclared = errors.New("Fonction non déclarée par le paquet installé de ce fournisseur.")

// declaredOperation reports whether the package declares this catalogue
// request (operation, kind, shelf, similar works).
func declaredOperation(m packageformat.Manifest, op string, q videocatalog.Query) bool {
	p := m.Provider
	if p == nil {
		return false
	}
	served := op == "profile" || slices.Contains(p.Kinds, q.Kind)
	switch op {
	case "discover":
		if m.Discovery == nil {
			return false
		}
		search, ok := m.Discovery.ForSearch(q.Kind)
		return served && ok && (q.ID == "" || search.Similar)
	case "shelf":
		if m.Discovery == nil {
			return false
		}
		_, ok := m.Discovery.ForShelf(q.Kind, q.Shelf)
		return served && ok
	case "profile", "posters":
		return served && slices.Contains(p.Catalogue, op)
	}
	return false
}

func (p *genericProvider) declares(op string) bool {
	m, pack := p.manifest()
	return pack != nil && m.Provider != nil && (slices.Contains(m.Provider.Catalogue, op) || servesMusic(m) && slices.Contains(m.Provider.Music, op))
}

// offersProfiles narrows ProfileProvider to the declared packages.
func (p *genericProvider) offersProfiles() bool { return p.declares("profile") }

// DiscoverySurfaceContext returns the installed package's declaration; no
// package or no declaration means an explicitly empty surface, never a
// fallback.
func (p *genericProvider) DiscoverySurfaceContext(ctx context.Context) (discovery.Surface, error) {
	empty := discovery.Surface{Version: 1}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	m, pack := p.manifest()
	if pack == nil || m.Discovery == nil {
		return empty, nil
	}
	return cloneDiscoverySurface(*m.Discovery), nil
}

// catalogue runs one declared metadata.video-catalog.v1 operation and checks
// the result against the contract and the package's image declarations.
func (p *genericProvider) catalogue(ctx context.Context, op string, q videocatalog.Query) (videocatalog.Result, error) {
	var sent videocatalog.Query
	raw, err := p.call(ctx, videocatalog.Capability, op, func(t transport.Profile, pack packageformat.Package) (any, error) {
		if !declaredOperation(pack.Manifest, op, q) {
			return nil, errGenericUndeclared
		}
		if q.Language == "" {
			q.Language = t.Language
		}
		if op == "shelf" {
			q.Region = t.Region
		}
		if q.Validate(op) != nil {
			return nil, errors.New("Requête de catalogue invalide.")
		}
		sent = q
		return q, nil
	}, genericCatalogueBudget)
	if err != nil {
		return videocatalog.Result{}, err
	}
	invalid := errors.New("Réponse du catalogue du fournisseur invalide.")
	var result videocatalog.Result
	if protocol.DecodeOne(raw, &result) != nil || result.Validate(op, sent) != nil {
		return result, invalid
	}
	for _, i := range result.Items {
		if !supportsProvider(p, i.Kind) || !p.validImage(i.ArtworkRef) {
			return result, invalid
		}
	}
	if person := result.Person; person != nil && !p.validImage(person.ArtworkRef) {
		return result, invalid
	}
	for _, poster := range result.Posters {
		if !p.validImage(poster.Ref) {
			return result, invalid
		}
	}
	return result, nil
}

// catalogueItem copies one item field by field; provenance is the host's.
func (p *genericProvider) catalogueItem(i videocatalog.Item) Metadata {
	return Metadata{Title: i.Title, Year: i.Year, Overview: i.Overview, ReleaseDate: i.ReleaseDate, ArtworkRef: i.ArtworkRef, Provider: p.id, ProviderID: i.ID, MatchState: "matched"}
}

func (p *genericProvider) cataloguePage(r videocatalog.Result) DiscoveryPage {
	out := DiscoveryPage{Items: []Metadata{}, Page: r.Page, Pages: r.Pages}
	for _, i := range r.Items {
		out.Items = append(out.Items, p.catalogueItem(i))
	}
	return out
}

func (p *genericProvider) Discover(ctx context.Context, _ string, q DiscoveryQuery) (DiscoveryPage, error) {
	if q.Kind == "music" && p.musicProvider() {
		return p.musicDiscover(ctx, q)
	}
	return providerResult(ctx, p, func(ctx context.Context) (DiscoveryPage, error) {
		r, err := p.catalogue(ctx, "discover", videocatalog.Query{Kind: q.Kind, Text: q.Query, ID: q.Seed, Page: q.Page})
		if err != nil {
			return DiscoveryPage{}, err
		}
		return p.cataloguePage(r), nil
	})
}

func (p *genericProvider) Shelf(ctx context.Context, _ string, shelf, kind string) (DiscoveryPage, error) {
	if p.musicProvider() {
		return p.musicShelf(ctx, shelf, kind)
	}
	return providerResult(ctx, p, func(ctx context.Context) (DiscoveryPage, error) {
		r, err := p.catalogue(ctx, "shelf", videocatalog.Query{Kind: kind, Shelf: shelf, Page: 1})
		if err != nil {
			return DiscoveryPage{}, err
		}
		return p.cataloguePage(r), nil
	})
}

func (p *genericProvider) Profile(ctx context.Context, _ string, id string, page int) (PersonProfile, error) {
	if p.musicProvider() {
		return p.musicProfile(ctx, id, page)
	}
	return providerResult(ctx, p, func(ctx context.Context) (PersonProfile, error) {
		r, err := p.catalogue(ctx, "profile", videocatalog.Query{ID: id, Page: page})
		if err != nil {
			return PersonProfile{}, err
		}
		person := r.Person
		out := PersonProfile{ID: id, Name: person.Name, Biography: person.Biography, Detail: person.Detail, Image: assetURL(p.id, person.ArtworkRef), Page: r.Page, Pages: r.Pages, Works: []discoveryWork{}}
		for _, i := range r.Items {
			out.Items = append(out.Items, ProfileItem{Kind: i.Kind, Metadata: p.catalogueItem(i)})
		}
		return out, nil
	})
}

// Posters returns no option when the package does not declare them.
func (p *genericProvider) Posters(ctx context.Context, _ string, s MetadataSelection, language string) ([]PosterOption, error) {
	if !p.declares("posters") {
		return []PosterOption{}, nil
	}
	return providerResult(ctx, p, func(ctx context.Context) ([]PosterOption, error) {
		r, err := p.catalogue(ctx, "posters", videocatalog.Query{Kind: s.Kind, ID: s.ID, Page: 1, Language: language})
		if err != nil {
			return nil, err
		}
		out := []PosterOption{}
		for _, i := range r.Posters {
			out = append(out, PosterOption{Ref: i.Ref, Language: i.Language, Width: i.Width, Height: i.Height})
		}
		return out, nil
	})
}

// ResolveIdentifier follows a declared identifier route on a declared JSON
// source. The module is not involved: the host reads one declared field.
func (p *genericProvider) ResolveIdentifier(ctx context.Context, _ string, q metadata.IdentifierQuery) (string, error) {
	if q.Validate() != nil {
		return "", errors.New("Identifiant demandé invalide.")
	}
	// An already stored provider identifier is local data, available while paused.
	if q.Namespace == p.id {
		return q.ID, nil
	}
	return providerResult(ctx, p, func(ctx context.Context) (string, error) {
		// Serialized with package changes, like module calls.
		select {
		case p.gate <- struct{}{}:
		case <-ctx.Done():
			return "", context.Cause(ctx)
		}
		defer func() { <-p.gate }()
		_, current := p.manifest()
		if current == nil || p.owner.extensionSafeMode {
			return "", errProviderModuleUnavailable
		}
		pack := *current
		profile, err := p.profile(ctx, pack)
		if err != nil {
			return "", err
		}
		route, source, path, err := metadata.IdentifierRequest(pack.Manifest.Identifiers, profile, q)
		if err != nil {
			return "", errors.New("Ce fournisseur installé ne propose pas cet identifiant. Vérifiez sa mise à jour dans Extensions.")
		}
		secret := ""
		if source.Auth != "" {
			store, e := p.settings(ctx, pack)
			if e != nil {
				return "", e
			}
			secret, _ = store.Secret(ctx, source.Credential)
		}
		call, err := p.genericSourceCall(source, path, nil, secret)
		if err != nil {
			return "", err
		}
		call.DB = p.owner.db
		call.Provider = p.id
		call.BeforeCommit = providerCommit
		var value string
		call.Validate = func(body []byte) error {
			var e error
			value, e = metadata.ExtractIdentifier(body, route.Field)
			return e
		}
		_, status, err := fetchProviderHTTP(ctx, call)
		if status != 0 && status != 200 {
			return "", fmt.Errorf("Identifiant indisponible auprès du fournisseur (HTTP %d).", status)
		}
		if err != nil {
			return "", fmt.Errorf("Le fournisseur n’a pas pu fournir un identifiant %s valide. Aucune demande envoyée.", strings.ToUpper(q.Namespace))
		}
		return value, nil
	})
}

// profilesOffered: the provider implements people pages and, when its
// package decides, declares them.
func profilesOffered(p MetadataProvider) (ProfileProvider, bool) {
	pp, ok := p.(ProfileProvider)
	if declared, has := p.(interface{ offersProfiles() bool }); ok && has && !declared.offersProfiles() {
		return nil, false
	}
	return pp, ok
}
