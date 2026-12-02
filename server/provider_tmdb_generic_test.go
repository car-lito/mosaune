package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"mosaune/extensionkit/authorization"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	f "mosaune/extensionkit/packageformat"
	bundled "mosaune/extensionkit/providers/tmdb"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// tmdbFakeSource is a local fictional TMDB: synthetic answers for the three
// declared origins, and the list of requests received (secrets included, so
// that both adapters are shown to authenticate the same way).
type tmdbFakeSource struct {
	mu       sync.Mutex
	requests []string
}

const tmdbFakeSecret = "fixturetoken0123456789abcdef"

func (s *tmdbFakeSource) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.requests
	s.requests = nil
	return out
}

func (s *tmdbFakeSource) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL.String()+" auth="+r.Header.Get("Authorization"))
	s.mu.Unlock()
	reply := func(status int, body []byte, kind string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {kind}}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	}
	if r.URL.Host == "image.tmdb.org" || r.URL.Host == "i.ytimg.com" {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 6)), nil)
		return reply(200, b.Bytes(), "image/jpeg")
	}
	if r.URL.Host != "api.themoviedb.org" {
		return reply(404, []byte(`{}`), "application/json")
	}
	bodies := map[string]string{
		"/3/search/movie": `{"page":1,"total_pages":3,"results":[{"id":42,"title":"Le Film","original_title":"The Film","release_date":"2020-05-01","overview":"Résumé.","poster_path":"/p42.jpg"},{"id":43,"title":"Autre film","release_date":"2021-01-01"},{"id":0,"title":"Ignoré"}]}`,
		"/3/search/tv":    `{"total_pages":1,"results":[{"id":77,"name":"La Série","original_name":"The Series","first_air_date":"2019-03-04","poster_path":"/s77.jpg"}]}`,
		"/3/movie/42": `{"id":42,"title":"Le Film","original_title":"The Film","release_date":"2020-05-01","overview":"Résumé complet.","poster_path":"/p42.jpg","runtime":118,"tagline":"Une accroche.","vote_average":7.4,"vote_count":321,"status":"Released",
			"genres":[{"name":"Drame"}],"production_countries":[{"name":"Belgium"}],"spoken_languages":[{"english_name":"French"}],
			"credits":{"cast":[{"id":7,"name":"Camille Essai","character":"Rôle","profile_path":"/c7.jpg"},{"id":8,"name":"Sans portrait","character":"Autre"}]},
			"videos":{"results":[{"name":"Teaser","key":"aaaaaaaaaaa","site":"YouTube","type":"Teaser","iso_639_1":"fr"},{"name":"Bande-annonce VF","key":"abcdefghijk","site":"YouTube","type":"Trailer","iso_639_1":"fr","official":true},{"name":"Trailer","key":"bcdefghijkl","site":"YouTube","type":"Trailer","iso_639_1":"en"},{"name":"Ailleurs","key":"cdefghijklm","site":"Vimeo","type":"Trailer"}]}}`,
		"/3/movie/42/recommendations": `{"total_pages":2,"results":[{"id":43,"title":"Autre film","release_date":"2021-01-01","poster_path":"/p43.jpg"}]}`,
		"/3/movie/now_playing":        `{"results":[{"id":44,"title":"À l’affiche","release_date":"2026-11-01","poster_path":"/p44.jpg"}]}`,
		"/3/movie/upcoming":           `{"results":[{"id":45,"title":"Bientôt","release_date":"2027-01-01"}]}`,
		"/3/tv/popular":               `{"results":[{"id":77,"name":"La Série","first_air_date":"2019-03-04","poster_path":"/s77.jpg"}]}`,
		"/3/tv/77": `{"id":77,"name":"La Série","original_name":"The Series","first_air_date":"2019-03-04","overview":"Une série.","poster_path":"/s77.jpg","status":"Returning Series",
			"seasons":[{"season_number":1,"name":"Saison 1","poster_path":"/s77-1.jpg","episode_count":8},{"season_number":2,"name":"Saison 2","episode_count":6}],
			"credits":{"cast":[]},"videos":{"results":[]}}`,
		"/3/tv/77/videos":             `{"results":[{"name":"Season trailer","key":"zyxwvutsrqp","site":"YouTube","type":"Trailer","iso_639_1":"en"}]}`,
		"/3/tv/77/season/1/episode/2": `{"name":"Épisode deux","overview":"Résumé de l’épisode."}`,
		"/3/person/7":                 `{"name":"Camille Essai","profile_path":"/c7.jpg","biography":"Biographie.","birthday":"1980-02-03","place_of_birth":"Liège","combined_credits":{"cast":[{"id":42,"title":"Le Film","media_type":"movie","release_date":"2020-05-01","poster_path":"/p42.jpg"},{"id":77,"name":"La Série","media_type":"tv","first_air_date":"2019-03-04"},{"id":5,"name":"Autre","media_type":"person"}]}}`,
		"/3/movie/42/images":          `{"posters":[{"file_path":"/a.jpg","iso_639_1":"en","width":500,"height":750,"vote_count":3},{"file_path":"/b.jpg","iso_639_1":"fr","width":500,"height":750,"vote_count":1},{"file_path":"/c.jpg","width":500,"height":750,"vote_count":9}]}`,
		"/3/tv/77/external_ids":       `{"tvdb_id":12345}`,
	}
	body, ok := bodies[r.URL.Path]
	if !ok {
		return reply(404, []byte(`{}`), "application/json")
	}
	return reply(200, []byte(body), "application/json")
}

// readyTMDBPorted installs the ported TMDB module through the normal routes
// under an isolated identity (provider tmdb-essai, module org.essai.tmdb),
// signed with a test key, then enables it, grants its network access and
// stores the fictional key.
func readyTMDBPorted(t *testing.T, c *catalog) *genericProvider {
	t.Helper()
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	m := bundled.GenericManifest("0.9.0")
	m.Name, m.Publisher = "TMDB (essai)", "Essai"
	m.Provider.ID, m.Descriptor.ID = "tmdb-essai", "org.essai.tmdb"
	code, err := os.ReadFile("../extension-kit/providers/tmdb/module-essai.wasm")
	if err != nil {
		t.Fatal("build the ported module first (node scripts/project.mjs check)", err)
	}
	raw, err := f.CreateWith(m, code, key, f.ValidateGeneric)
	if err != nil {
		t.Fatal(err)
	}
	pack, _, err := f.ParseSigned(raw, []ed25519.PublicKey{pub}, version, f.ValidateGeneric)
	if err != nil {
		t.Fatal(err)
	}
	h, token := handlerFor(t, c, "video")
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	p := c.provider("tmdb-essai").(*genericProvider)
	if err = p.setProviderEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	access := p.ServiceAccess()
	state, err := access.read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = access.apply(ctx, authorization.Patch{Revision: &state.Revision, Granted: state.Requested}); err != nil {
		t.Fatal(err)
	}
	if w := call(t, h, "PUT", "/api/v1/extensions/org.essai.tmdb/configuration", token, map[string]any{"values": map[string]string{"apiToken": tmdbFakeSecret}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	return p
}

// E3 lot 2b, step 2 (#3): the TMDB module ported to metadata.http.v1, run by
// the generic adapter from its declarations only, gives the same results and
// sends the same requests as the signed 0.8.0 release run by the TMDB host
// adapter, on the same fictional source: search, details (film, series,
// episode, trailers), discovery, similar works, shelves, people, posters,
// identifiers and images.
func TestTMDBPortMatchesHostAdapter(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	legacy := c.provider("tmdb").(*tmdbProvider)
	pack, err := f.Parse(providerIdentifiersExample, trustedProviderKey(), version)
	if err != nil {
		t.Fatal(err)
	}
	removeTMDBPackageFixture(t, legacy)
	if err = legacy.installPackage(ctx, pack, "", false); err != nil {
		t.Fatal(err)
	}
	grantTMDBAccess(t, legacy)
	if err = legacy.setExtension(ctx, true); err != nil {
		t.Fatal(err)
	}
	ported := readyTMDBPorted(t, c)
	source := &tmdbFakeSource{}
	legacy.client.Transport, ported.client.Transport = source, source

	// Both adapters must agree on provider information beyond the identity.
	a, b := legacy.Info(), ported.Info()
	a.Name, b.Name = "", ""
	b.ID = "tmdb"
	if a.DetailVersion != b.DetailVersion || a.AttributionLogo != b.AttributionLogo || a.Attribution != b.Attribution || a.Website != b.Website || !reflect.DeepEqual(a.Kinds, b.Kinds) || !reflect.DeepEqual(a.NetworkHosts, b.NetworkHosts) || a.RequiresCredential != b.RequiresCredential {
		t.Fatalf("info differs:\nhost    %+v\nported  %+v", a, b)
	}
	surface, err := ported.DiscoverySurfaceContext(ctx)
	if err != nil || !reflect.DeepEqual(surface, bundled.DiscoverySurface()) {
		t.Fatal("discovery surface", surface, err)
	}
	if kinds := ported.ImageReferenceKinds("yt:abcdefghijk"); !reflect.DeepEqual(kinds, legacy.ImageReferenceKinds("yt:abcdefghijk")) {
		t.Fatal("thumbnail reference kinds", kinds)
	}

	same := func(name string, run func(p MetadataProvider) (any, error)) {
		t.Helper()
		source.take()
		want, errA := run(legacy)
		sentA := source.take()
		got, errB := run(ported)
		sentB := source.take()
		if errA != nil || errB != nil {
			t.Fatalf("%s: host=%v ported=%v", name, errA, errB)
		}
		ja, _ := json.Marshal(want)
		jb, _ := json.Marshal(got)
		if string(ja) != strings.ReplaceAll(string(jb), "tmdb-essai", "tmdb") {
			t.Fatalf("%s results differ:\nhost    %s\nported  %s", name, ja, jb)
		}
		if len(sentA) == 0 || !reflect.DeepEqual(sentA, sentB) {
			t.Fatalf("%s requests differ:\nhost    %q\nported  %q", name, sentA, sentB)
		}
	}
	same("film search", func(p MetadataProvider) (any, error) {
		return p.Search(ctx, tmdbFakeSecret, MetadataQuery{Kind: "films", Title: "Le Film", Year: 2020})
	})
	same("series search", func(p MetadataProvider) (any, error) {
		return p.Search(ctx, tmdbFakeSecret, MetadataQuery{Kind: "series", Title: "La Série"})
	})
	same("film details", func(p MetadataProvider) (any, error) {
		return p.Details(ctx, tmdbFakeSecret, MetadataSelection{Kind: "films", ID: "42"})
	})
	same("episode details", func(p MetadataProvider) (any, error) {
		return p.Details(ctx, tmdbFakeSecret, MetadataSelection{Kind: "series", ID: "77", Season: 1, Episode: 2})
	})
	type catalogue interface {
		Discover(context.Context, string, DiscoveryQuery) (DiscoveryPage, error)
		Shelf(context.Context, string, string, string) (DiscoveryPage, error)
		Profile(context.Context, string, string, int) (PersonProfile, error)
		Posters(context.Context, string, MetadataSelection, string) ([]PosterOption, error)
		ResolveIdentifier(context.Context, string, metadata.IdentifierQuery) (string, error)
	}
	same("discovery", func(p MetadataProvider) (any, error) {
		return p.(catalogue).Discover(ctx, tmdbFakeSecret, DiscoveryQuery{Kind: "films", Query: "Film", Page: 2})
	})
	same("similar works", func(p MetadataProvider) (any, error) {
		return p.(catalogue).Discover(ctx, tmdbFakeSecret, DiscoveryQuery{Kind: "films", Seed: "42", Page: 1})
	})
	for _, shelf := range [][2]string{{"now_playing", "films"}, {"upcoming", "films"}, {"popular", "series"}} {
		same("shelf "+shelf[0], func(p MetadataProvider) (any, error) {
			return p.(catalogue).Shelf(ctx, tmdbFakeSecret, shelf[0], shelf[1])
		})
	}
	same("person", func(p MetadataProvider) (any, error) { return p.(catalogue).Profile(ctx, tmdbFakeSecret, "7", 1) })
	same("posters", func(p MetadataProvider) (any, error) {
		return p.(catalogue).Posters(ctx, tmdbFakeSecret, MetadataSelection{Kind: "films", ID: "42"}, "")
	})
	same("tvdb identifier", func(p MetadataProvider) (any, error) {
		return p.(catalogue).ResolveIdentifier(ctx, tmdbFakeSecret, metadata.IdentifierQuery{Kind: "series", ID: "77", Namespace: "tvdb"})
	})
	same("poster image", func(p MetadataProvider) (any, error) { return p.Artwork(ctx, tmdbFakeSecret, "/p42.jpg") })
	same("trailer thumbnail", func(p MetadataProvider) (any, error) { return p.Artwork(ctx, tmdbFakeSecret, "yt:abcdefghijk") })

	// The film's trailers really went through the declared video links.
	md, err := ported.Details(ctx, "", MetadataSelection{Kind: "films", ID: "42"})
	if err != nil || len(md.Trailers) != 2 || md.Trailers[0].URL != "https://www.youtube.com/watch?v=abcdefghijk" || md.Trailers[0].Thumbnail != assetURL("tmdb-essai", "yt:abcdefghijk") || md.DetailVersion != 2 {
		t.Fatal("ported trailers", md.Trailers, md.DetailVersion, err)
	}
}
