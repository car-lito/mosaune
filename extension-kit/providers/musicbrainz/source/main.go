// MusicBrainz provider module for the generic adapter (E3 lot 2c, voie A).
// It reuses the existing music-results code (modules/musicresults: request
// plans, reply decoding and image workflow) and serves the common contracts
// metadata.music-catalog.v1 and metadata.visual.v1. It reads MusicBrainz only
// through the host service metadata.http.v1 on its declared sources; the host
// executes the image steps. No database, files, credentials or own network.
package main

import (
	music "mosaune/extensionkit/capabilities/musiccatalog/v1"
	d "mosaune/extensionkit/capabilities/musicresults/v1"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	"mosaune/extensionkit/modules/musicresults"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/sdk"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Set per release with -ldflags "-X main.buildVersion=…".
var buildVersion = "0.1.0"

// Changed only for an isolated test identity.
var providerID = "musicbrainz"

func fail(code string) (any, *protocol.Failure) {
	return nil, &protocol.Failure{Code: code, Message: "MusicBrainz ne peut pas répondre pour le moment."}
}

// clip keeps a single line of at most n bytes, cut on a character boundary,
// as the common contracts require.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\x00", "")), " ")
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// request runs one plan of the reused code on the declared MusicBrainz source.
func request(r d.Request) (d.Result, bool) {
	plan, err := musicresults.Plan(r)
	if err != nil {
		return d.Result{}, false
	}
	query := map[string]string{"fmt": "json"}
	for k, v := range plan.Params {
		query[k] = v
	}
	body, err := sdk.ReadService("metadata.http.v1", "get", map[string]any{"source": "musicbrainz", "path": plan.Path, "query": query})
	if err != nil {
		return d.Result{}, false
	}
	out, err := musicresults.Decode(d.Query{Operation: plan.Decode, ID: plan.ID, Page: r.Page, Body: body})
	return out, err == nil
}

func people(in []d.Contributor) []music.Person {
	out := []music.Person{}
	for _, p := range in {
		if name := clip(p.Name, 300); name != "" && len(out) < 30 {
			out = append(out, music.Person{ID: p.ID, Name: name, Role: clip(p.Role, 300)})
		}
	}
	return out
}

// release converts an edition of the reused code; its image reference goes
// through the common image workflow.
func release(m d.Item) music.Release {
	r := music.Release{ID: m.ProviderID, Title: clip(m.Title, 500), Artist: clip(m.Artist, 500), AlbumArtist: clip(m.AlbumArtist, 500), Edition: clip(m.Edition, 500), Year: m.Year, ReleaseDate: clip(m.ReleaseDate, 40), Contributors: people(m.Contributors), Presentation: m.Presentation}
	if m.ArtworkRef != "" {
		r.ArtworkRef = visual.Prefix + "release/" + m.ArtworkRef
	}
	for _, t := range m.Tracks {
		title := clip(t.Title, 500)
		if title == "" {
			title = "Piste " + strconv.Itoa(t.Number)
		}
		id := t.ID
		if !music.ID.MatchString(id) {
			id = ""
		}
		r.Tracks = append(r.Tracks, music.Track{ID: id, Title: title, Disc: t.Disc, Number: t.Number, Duration: t.Duration, Artists: people(t.Artists)})
	}
	return r
}

func page(r d.Result, at int) music.Result {
	out := music.Result{Page: at, Pages: max(at, min(r.Pages, 50))}
	for _, m := range r.Items {
		if len(out.Releases) < 20 {
			out.Releases = append(out.Releases, release(m))
		}
	}
	return out
}

func catalogue(r protocol.Request) (any, *protocol.Failure) {
	var q music.Query
	if protocol.DecodeOne(r.Payload, &q) != nil || q.Validate(r.Operation) != nil || q.ID != "" && !d.ID.MatchString(q.ID) {
		return fail("invalid_query")
	}
	var out music.Result
	ok := true
	switch r.Operation {
	case music.OpSearch:
		var res d.Result
		res, ok = request(d.Request{Operation: "discover", Title: q.Text, Page: q.Page})
		out = page(res, q.Page)
	case music.OpMatch:
		var res d.Result
		res, ok = request(d.Request{Operation: "match", Title: q.Title, Artist: q.Artist, Page: q.Page})
		out = page(res, q.Page)
	case music.OpSimilar:
		// Other editions of the edition's first credited artist.
		var seed d.Result
		if seed, ok = request(d.Request{Operation: "seed", ID: q.ID, Page: 1}); ok && seed.ArtistID != "" {
			var res d.Result
			res, ok = request(d.Request{Operation: "artist-releases", ID: seed.ArtistID, Page: q.Page})
			out = page(res, q.Page)
		} else {
			out = music.Result{Page: q.Page, Pages: q.Page}
		}
	case music.OpShelf:
		if q.Shelf != "upcoming" || q.ID == "" {
			return fail("invalid_query")
		}
		var res d.Result
		res, ok = request(d.Request{Operation: "upcoming", ID: q.ID, Date: q.Date, Page: 1})
		out = page(res, 1)
		out.Pages = 1
	case music.OpRelease:
		var res d.Result
		if res, ok = request(d.Request{Operation: "release", ID: q.ID, Page: 1}); ok && len(res.Items) == 1 {
			out = music.Result{Page: 1, Pages: 1, Releases: []music.Release{release(res.Items[0])}}
		} else {
			ok = false
		}
	case music.OpLink:
		// MusicBrainz edition addresses: https://musicbrainz.org/release/<id>.
		u, err := url.Parse(q.Link)
		id, found := "", false
		if err == nil && u.Scheme == "https" && u.Host == "musicbrainz.org" && u.User == nil {
			id, found = strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), "/release/")
		}
		if !found || !d.ID.MatchString(id) {
			return fail("invalid_query")
		}
		out = music.Result{Page: 1, Pages: 1, ID: id}
	case music.OpProfile:
		var artist, res d.Result
		if artist, ok = request(d.Request{Operation: "artist", ID: q.ID, Page: q.Page}); ok {
			res, ok = request(d.Request{Operation: "artist-releases", ID: q.ID, Page: q.Page})
		}
		name := clip(artist.Name, 300)
		if name == "" {
			ok = false
		}
		out = page(res, q.Page)
		out.Artist = &music.Artist{ID: q.ID, Name: name, Detail: clip(artist.Detail, 600), ArtworkRef: visual.Prefix + "artist/" + q.ID}
	case music.OpArtists:
		var res d.Result
		res, ok = request(d.Request{Operation: "artists", Title: q.Text, Page: 1})
		out = music.Result{Page: 1, Pages: 1, Artists: people(res.Artists)}
	default:
		return fail("unsupported_operation")
	}
	if !ok {
		return fail("provider_unavailable")
	}
	if out.Validate(r.Operation, q) != nil {
		return fail("invalid_result")
	}
	return out, nil
}

// imageSource names the declared image source of an absolute address.
func imageSource(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return map[string]string{"upload.wikimedia.org": "upload", "thumb.wikimedia.org": "thumb"}[u.Host]
}

// visualStep runs one step of the reused image workflow: covers (Cover Art
// Archive, edition then group) and portraits (MusicBrainz → Wikidata →
// Commons). A portrait ends with its image request and the credit read on
// Commons, so the host serves exactly the credited image.
func visualStep(r protocol.Request) (any, *protocol.Failure) {
	var q visual.Query
	if protocol.DecodeOne(r.Payload, &q) != nil || q.Validate() != nil {
		return fail("invalid_query")
	}
	kind, ref, _ := strings.Cut(strings.TrimPrefix(q.Ref, visual.Prefix), "/")
	operation := map[string]string{"release": "artwork", "artist": "artist"}[kind]
	if operation == "" {
		return fail("invalid_query")
	}
	step, err := musicresults.Visual(d.VisualQuery{Operation: operation, Ref: ref, State: q.State, Status: q.Status, Body: q.Body})
	if err != nil {
		return fail("invalid_query")
	}
	out := visual.Step{State: step.State}
	switch {
	case step.Missing:
		out = visual.Step{Missing: true}
	case step.Photo != nil:
		p := step.Photo
		out.Fetch = &visual.Fetch{Source: imageSource(p.URL), URL: p.URL, Image: true}
		out.Credit = &visual.Credit{Author: credit(p.Credit, 300), License: credit(p.License, 100)}
		if len(p.Source) <= 500 {
			out.Credit.Page = p.Source
		}
	case step.Fetch.Source == "image":
		out.Fetch = &visual.Fetch{Source: imageSource(step.Fetch.Path), URL: step.Fetch.Path, Image: true}
	default:
		f := step.Fetch
		out.Fetch = &visual.Fetch{Source: f.Source, Path: f.Path, Image: f.Image}
		if !f.Image {
			out.Fetch.Query = map[string]string{}
			for k, v := range f.Params {
				out.Fetch.Query[k] = v
			}
			if f.Source == "musicbrainz" {
				out.Fetch.Query["fmt"] = "json"
			}
		}
	}
	if out.Validate() != nil {
		return fail("invalid_result")
	}
	return out, nil
}

// credit keeps a credit as plain single-line text.
func credit(s string, n int) string {
	return clip(strings.NewReplacer("<", "", ">", "").Replace(s), n)
}

func handle(r protocol.Request) (any, *protocol.Failure) {
	switch {
	case r.Capability == "system.health.v1" && r.Operation == "check":
		return map[string]string{"version": buildVersion, "provider": providerID}, nil
	case r.Capability == music.Capability:
		return catalogue(r)
	case r.Capability == visual.Capability && r.Operation == visual.Operation:
		return visualStep(r)
	}
	return fail("unsupported_operation")
}

// The larger envelope carries one image workflow reply (visual.MaxBody).
func main() { _ = sdk.ServeSized(os.Stdin, os.Stdout, 1<<20, handle) }
