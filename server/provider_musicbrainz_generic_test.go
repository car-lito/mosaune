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
	f "mosaune/extensionkit/packageformat"
	bundled "mosaune/extensionkit/providers/musicbrainz"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Synthetic MusicBrainz identities of the fixture, never real entries.
const (
	mbFixtureRelease  = "11111111-1111-4111-8111-111111111111"
	mbFixtureGroup    = "21111111-1111-4111-8111-111111111111"
	mbFixtureRelease2 = "12222222-2222-4222-8222-222222222222"
	mbFixtureGroup2   = "22222222-2222-4222-8222-222222222222"
	mbFixtureArtist   = "a1111111-1111-4111-8111-111111111111"
)

// mbFakeSource is a local fictional MusicBrainz, Cover Art Archive, Wikidata
// and Commons: synthetic answers and the list of requests received.
type mbFakeSource struct {
	mu       sync.Mutex
	requests []string
}

func (s *mbFakeSource) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.requests
	s.requests = nil
	return out
}

func (s *mbFakeSource) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, r.URL.String())
	s.mu.Unlock()
	reply := func(status int, body string, header http.Header) (*http.Response, error) {
		if header == nil {
			header = http.Header{"Content-Type": {"application/json"}}
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	jpg := func() (*http.Response, error) {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 6, 6)), nil)
		return reply(200, b.String(), http.Header{"Content-Type": {"image/jpeg"}})
	}
	moved := func(to string) (*http.Response, error) {
		return reply(307, "", http.Header{"Location": {to}})
	}
	credit := `"artist-credit":[{"name":"Camille Essai","joinphrase":" & ","artist":{"id":"` + mbFixtureArtist + `","name":"Camille Essai"}},{"name":"Invitée","artist":{"id":"b2222222-2222-4222-8222-222222222222","name":"Invitée"}}]`
	short := func(id, group, title, kind, date string) string {
		return `{"id":"` + id + `","title":"` + title + `","date":"` + date + `","country":"BE","disambiguation":"édition test","release-group":{"id":"` + group + `","primary-type":"` + kind + `"},` + credit + `}`
	}
	list := `{"count":25,"releases":[` + short(mbFixtureRelease, mbFixtureGroup, "Album d’essai", "Album", "2020-05-01") + `,` + short(mbFixtureRelease2, mbFixtureGroup2, "Single d’essai", "Single", "2021") + `,{"id":"not-an-id","title":"Ignorée"}]}`
	q := r.URL.Query()
	switch r.URL.Host + r.URL.Path {
	case "musicbrainz.org/ws/2/release/":
		return reply(200, list, nil)
	case "musicbrainz.org/ws/2/release/" + mbFixtureRelease:
		return reply(200, `{"id":"`+mbFixtureRelease+`","title":"Album d’essai","date":"2020-05-01","country":"BE","release-group":{"id":"`+mbFixtureGroup+`","primary-type":"Album"},`+credit+`,
			"media":[{"position":1,"format":"CD","tracks":[{"id":"c1111111-1111-4111-8111-111111111111","title":"Aube","position":1,"length":215000},{"id":"c2222222-2222-4222-8222-222222222222","position":2,"recording":{"title":"Midi","length":198000,"artist-credit":[{"name":"Invitée","artist":{"id":"b2222222-2222-4222-8222-222222222222","name":"Invitée"}}]}}]}]}`, nil)
	case "musicbrainz.org/ws/2/release/" + mbFixtureRelease2:
		return reply(200, `{"id":"`+mbFixtureRelease2+`","title":"Single d’essai","release-group":{"id":"`+mbFixtureGroup2+`","primary-type":"Single"},`+credit+`}`, nil)
	case "musicbrainz.org/ws/2/artist/" + mbFixtureArtist:
		if q.Get("inc") == "url-rels" {
			return reply(200, `{"id":"`+mbFixtureArtist+`","relations":[{"type":"official homepage","url":{"resource":"https://exemple.invalid"}},{"type":"wikidata","url":{"resource":"https://www.wikidata.org/wiki/Q42"}}]}`, nil)
		}
		return reply(200, `{"id":"`+mbFixtureArtist+`","name":"Camille Essai","country":"BE","disambiguation":"artiste fictive"}`, nil)
	case "musicbrainz.org/ws/2/artist/":
		return reply(200, `{"artists":[{"id":"`+mbFixtureArtist+`","name":"Camille Essai","disambiguation":"artiste fictive"},{"id":"bad","name":"Ignorée"}]}`, nil)
	case "www.wikidata.org/w/api.php":
		return reply(200, `{"claims":{"P18":[{"rank":"deprecated","mainsnak":{"datavalue":{"value":"Ancien.jpg"}}},{"rank":"normal","mainsnak":{"datavalue":{"value":"Portrait essai.jpg"}}}]}}`, nil)
	case "commons.wikimedia.org/w/api.php":
		return reply(200, `{"query":{"pages":{"7":{"imageinfo":[{"thumburl":"https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/Portrait_essai.jpg/320px-Portrait_essai.jpg","url":"https://upload.wikimedia.org/wikipedia/commons/a/ab/Portrait_essai.jpg","extmetadata":{"Artist":{"value":"<a href=\"x\">Photographe</a> fictif"},"LicenseShortName":{"value":"CC BY-SA 4.0"}}}]}}}}`, nil)
	case "upload.wikimedia.org/wikipedia/commons/thumb/a/ab/Portrait_essai.jpg/320px-Portrait_essai.jpg":
		return jpg()
	// Edition cover: Cover Art Archive redirects to archive.org, which
	// redirects to one of its storage hosts.
	case "coverartarchive.org/release/" + mbFixtureRelease + "/front-500":
		return moved("https://archive.org/download/mbid-" + mbFixtureRelease + "/front.jpg")
	case "archive.org/download/mbid-" + mbFixtureRelease + "/front.jpg":
		return moved("https://ia800100.us.archive.org/1/items/mbid-" + mbFixtureRelease + "/front.jpg")
	case "ia800100.us.archive.org/1/items/mbid-" + mbFixtureRelease + "/front.jpg":
		return jpg()
	// Group cover, served directly, after a missing edition cover.
	case "coverartarchive.org/release-group/" + mbFixtureGroup2 + "/front-500":
		return jpg()
	}
	return reply(404, `{}`, nil)
}

// readyMusicBrainzPorted installs the ported MusicBrainz module through the
// normal routes under an isolated identity (provider musicbrainz-essai,
// module org.essai.musicbrainz), signed with a test key, then enables it and
// grants its network access.
func readyMusicBrainzPorted(t *testing.T, c *catalog) *genericProvider {
	t.Helper()
	ctx := context.Background()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: pub}} }
	m := bundled.GenericManifest("0.1.0")
	m.Name, m.Publisher = "MusicBrainz (essai)", "Essai"
	m.Provider.ID, m.Descriptor.ID = "musicbrainz-essai", "org.essai.musicbrainz"
	// Only the identity changes: settings (none), capabilities, sources and
	// declarations are the real manifest's (#15).
	if !reflect.DeepEqual(m.Settings, bundled.GenericManifest("0.1.0").Settings) || len(m.Settings.Fields) != 0 {
		t.Fatal("manifest altered for the test")
	}
	code, err := os.ReadFile("../extension-kit/providers/musicbrainz/module-essai.wasm")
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
	h, token := handlerFor(t, c, "video,music")
	if w := uploadArchive(t, h, token, "/api/v1/provider-package-installs/install", pack.Archive, pack.Checksum, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	p := c.provider("musicbrainz-essai").(*genericProvider)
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
	return p
}

// mbComparable removes what differs by design between the two adapters: the
// provider identity and the image reference form (the package's images go
// through the common workflow, "visual:release/…"). Presentations (label,
// keywords, preview) are compared as they are.
func mbComparable(v any) string {
	raw, _ := json.Marshal(v)
	var data any
	_ = json.Unmarshal(raw, &data)
	var walk func(any) any
	walk = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			for k, v := range t {
				t[k] = walk(v)
			}
		case []any:
			for i, v := range t {
				t[i] = walk(v)
			}
		case string:
			return strings.ReplaceAll(strings.TrimPrefix(t, "visual:release/"), "musicbrainz-essai", "musicbrainz")
		}
		return x
	}
	out, _ := json.Marshal(walk(data))
	return string(out)
}

// E3 lot 2c, step 2 (#3): the MusicBrainz module built from the existing
// music-results code, run by the generic adapter from its package only,
// gives the same results and sends the same requests as the current
// MusicBrainz adapter, on the same fictional source, including the edition
// covers redirected to archive.org storage hosts. Differences by design are
// listed in mbComparable; the package also shows its subdomain scope.
func TestMusicBrainzPortMatchesHostAdapter(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	legacy := c.provider("musicbrainz").(*musicBrainzProvider)
	ported := readyMusicBrainzPorted(t, c)
	source := &mbFakeSource{}
	legacy.client.Transport, ported.client.Transport = source, source

	a, b := legacy.Info(), ported.Info()
	// The current adapter accepts *.archive.org without showing it; the
	// package declares that scope and the consent covers it.
	a.NetworkHosts = append(a.NetworkHosts, "*.archive.org")
	slices.Sort(a.NetworkHosts)
	slices.Sort(b.NetworkHosts)
	if a.DetailVersion != b.DetailVersion || a.Attribution != b.Attribution || a.Website != b.Website || !reflect.DeepEqual(a.Kinds, b.Kinds) || !reflect.DeepEqual(a.NetworkHosts, b.NetworkHosts) || a.RequiresCredential != b.RequiresCredential {
		t.Fatalf("info differs:\nhost    %+v\nported  %+v", a, b)
	}
	surface, err := ported.DiscoverySurfaceContext(ctx)
	if err != nil || !reflect.DeepEqual(surface, legacy.legacyDiscoverySurface()) {
		t.Fatal("discovery surface", surface, err)
	}

	same := func(name string, sameRequests bool, run func(p MetadataProvider) (any, error)) {
		t.Helper()
		source.take()
		want, errA := run(legacy)
		sentA := source.take()
		got, errB := run(ported)
		sentB := source.take()
		if errA != nil || errB != nil {
			t.Fatalf("%s: host=%v ported=%v", name, errA, errB)
		}
		if ja, jb := mbComparable(want), mbComparable(got); ja != jb {
			t.Fatalf("%s results differ:\nhost    %s\nported  %s", name, ja, jb)
		}
		// Each adapter keeps its own response cache: an edition read earlier is
		// served from it, by both.
		if sameRequests && !reflect.DeepEqual(sentA, sentB) {
			t.Fatalf("%s requests differ:\nhost    %q\nported  %q", name, sentA, sentB)
		}
	}
	same("search", true, func(p MetadataProvider) (any, error) {
		return p.Search(ctx, "", MetadataQuery{Kind: "music", Title: "Album d’essai"})
	})
	same("discovery", true, func(p MetadataProvider) (any, error) {
		return p.(interface {
			Discover(context.Context, string, DiscoveryQuery) (DiscoveryPage, error)
		}).Discover(ctx, "", DiscoveryQuery{Kind: "music", Query: "Essai", Page: 2})
	})
	same("similar editions", true, func(p MetadataProvider) (any, error) {
		return p.(interface {
			Discover(context.Context, string, DiscoveryQuery) (DiscoveryPage, error)
		}).Discover(ctx, "", DiscoveryQuery{Kind: "music", Seed: mbFixtureRelease, Page: 1})
	})
	same("edition with tracks", true, func(p MetadataProvider) (any, error) {
		return p.Details(ctx, "", MetadataSelection{Kind: "music", ID: mbFixtureRelease})
	})
	same("album match by title", true, func(p MetadataProvider) (any, error) {
		return p.(AlbumMatchProvider).MatchAlbums(ctx, "", AlbumMatchQuery{Title: "Album d’essai", Artist: "Camille Essai", Page: 1})
	})
	same("album match by link", true, func(p MetadataProvider) (any, error) {
		return p.(AlbumMatchProvider).MatchAlbums(ctx, "", AlbumMatchQuery{ID: "https://musicbrainz.org/release/" + mbFixtureRelease + "/", Page: 1})
	})
	same("album match by identifier", true, func(p MetadataProvider) (any, error) {
		return p.(AlbumMatchProvider).MatchAlbums(ctx, "", AlbumMatchQuery{ID: mbFixtureRelease, Page: 1})
	})
	same("artist identification", true, func(p MetadataProvider) (any, error) {
		return p.(ArtistResolver).ResolveArtist(ctx, "Camille Essai")
	})
	// A shelf has a single page in the common contract.
	same("upcoming shelf", true, func(p MetadataProvider) (any, error) {
		page, err := p.(ShelfProvider).Shelf(ctx, "", "upcoming", mbFixtureArtist)
		page.Pages = 1
		return page, err
	})
	// Profile: same artist, discography and photo credit. The image address
	// differs by design: the package's photo is stored with its credit and
	// served from there (#12), so the requests differ too.
	same("artist profile", false, func(p MetadataProvider) (any, error) {
		profile, err := p.(ProfileProvider).Profile(ctx, "", mbFixtureArtist, 1)
		if err == nil && (profile.Image == "" || profile.ImageCredit != "Photographe fictif" || profile.ImageLicense != "CC BY-SA 4.0" || profile.ImageSource != "https://commons.wikimedia.org/wiki/File:Portrait%20essai.jpg") {
			t.Fatalf("photo credit %+v", profile)
		}
		profile.Image, profile.Works = "", nil
		return profile, err
	})

	// Group cover after a missing edition cover: same image, same requests.
	source.take()
	want, err := legacy.Artwork(ctx, "", mbFixtureRelease2+"/"+mbFixtureGroup2)
	sentA := source.take()
	got, errB := ported.Artwork(ctx, "", "visual:release/"+mbFixtureRelease2+"/"+mbFixtureGroup2)
	sentB := source.take()
	if err != nil || errB != nil || !bytes.Equal(want, got) || !reflect.DeepEqual(sentA, sentB) {
		t.Fatalf("group cover: host=%v ported=%v\nhost    %q\nported  %q", err, errB, sentA, sentB)
	}
	// Edition cover through Cover Art Archive → archive.org → storage host:
	// same image, same requests, now declared by the package.
	source.take()
	want, err = legacy.Artwork(ctx, "", mbFixtureRelease+"/"+mbFixtureGroup)
	sentA = source.take()
	got, errB = ported.Artwork(ctx, "", "visual:release/"+mbFixtureRelease+"/"+mbFixtureGroup)
	sentB = source.take()
	if err != nil || errB != nil || len(got) == 0 || !bytes.Equal(want, got) || !reflect.DeepEqual(sentA, sentB) || !slices.ContainsFunc(sentB, func(r string) bool { return strings.Contains(r, "ia800100.us.archive.org") }) {
		t.Fatalf("edition cover: host=%v ported=%v\nhost    %q\nported  %q", err, errB, sentA, sentB)
	}
	// Labels decided by the module reach both lists and details.
	for _, run := range []func() (Metadata, error){
		func() (Metadata, error) {
			return ported.Details(ctx, "", MetadataSelection{Kind: "music", ID: mbFixtureRelease2})
		},
		func() (Metadata, error) {
			page, err := ported.Discover(ctx, "", DiscoveryQuery{Kind: "music", Query: "Essai", Page: 1})
			if err != nil || len(page.Items) < 2 {
				return Metadata{}, err
			}
			return page.Items[1], nil
		},
	} {
		md, err := run()
		if err != nil || md.Presentation == nil || md.Presentation.Label != "Single" || md.Presentation.Preview == nil || md.Presentation.Preview.AspectRatio != 1 {
			t.Fatal("presentation", err, md.Presentation)
		}
	}
}
