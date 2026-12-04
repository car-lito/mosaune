// Music demonstration provider for E3 lot 2c: a fictional source, never a
// real service. The module runs through the host's generic adapter
// (metadata.v1, kind "music"): it reads the fictional catalogue only through
// the host service metadata.http.v1, answers metadata.music-catalog.v1 and
// drives its images with metadata.visual.v1. It has no database, files,
// credentials or direct network access.
package main

import (
	"encoding/json"
	music "mosaune/extensionkit/capabilities/musiccatalog/v1"
	visual "mosaune/extensionkit/capabilities/visual/v1"
	presentation "mosaune/extensionkit/presentation/v1"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/sdk"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Set per release with -ldflags "-X main.buildVersion=…".
var buildVersion = "1.0.0"

var providerID = "musique-exemple"

// References of the fictional catalogue; checked before building a path.
var reference = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func fail(code string) (any, *protocol.Failure) {
	return nil, &protocol.Failure{Code: code, Message: "Source musicale d’exemple indisponible."}
}

func read(path string, query map[string]string, out any) error {
	data, err := sdk.ReadService("metadata.http.v1", "get", map[string]any{"source": "catalogue", "path": path, "query": query})
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

type person struct {
	Ref  string `json:"ref"`
	Nom  string `json:"nom"`
	Role string `json:"role"`
}

type edition struct {
	Ref      string   `json:"ref"`
	Titre    string   `json:"titre"`
	Artiste  string   `json:"artiste"`
	Annee    int      `json:"annee"`
	Date     string   `json:"date"`
	Edition  string   `json:"edition"`
	Pochette bool     `json:"pochette"`
	Type     string   `json:"type"`
	Formes   []string `json:"formes"`
	Artistes []person `json:"artistes"`
	Pistes   []struct {
		Ref      string   `json:"ref"`
		Titre    string   `json:"titre"`
		Disque   int      `json:"disque"`
		Numero   int      `json:"numero"`
		Duree    int      `json:"duree"`
		Artistes []person `json:"artistes"`
	} `json:"pistes"`
}

func people(in []person) []music.Person {
	out := []music.Person{}
	for _, p := range in {
		if reference.MatchString(p.Ref) && len(out) < 30 {
			out = append(out, music.Person{ID: p.Ref, Name: p.Nom, Role: p.Role})
		}
	}
	return out
}

func (e edition) release(tracks bool) music.Release {
	r := music.Release{ID: e.Ref, Title: e.Titre, Artist: e.Artiste, AlbumArtist: e.Artiste, Edition: e.Edition, Year: e.Annee, ReleaseDate: e.Date, Contributors: people(e.Artistes)}
	if e.Pochette {
		r.ArtworkRef = visual.Prefix + "pochette/" + e.Ref
	}
	// The module names its own release types; the host keeps no list of them.
	if e.Type != "" {
		r.Presentation = &presentation.Result{Version: 1, Label: e.Type, Keywords: e.Formes, Preview: &presentation.Preview{AspectRatio: 1, Shape: "rectangle", Fit: "cover"}}
	}
	if tracks {
		for _, t := range e.Pistes {
			if len(r.Tracks) < 200 {
				r.Tracks = append(r.Tracks, music.Track{ID: t.Ref, Title: t.Titre, Disc: t.Disque, Number: t.Numero, Duration: t.Duree, Artists: people(t.Artistes)})
			}
		}
	}
	return r
}

// list reads a page of editions.
func list(path string, query map[string]string, page int) (music.Result, bool) {
	var reply struct {
		Pages    int       `json:"pages"`
		Editions []edition `json:"editions"`
	}
	if read(path, query, &reply) != nil {
		return music.Result{}, false
	}
	out := music.Result{Page: page, Pages: max(page, min(reply.Pages, 50))}
	for _, e := range reply.Editions {
		if reference.MatchString(e.Ref) && len(out.Releases) < 20 {
			out.Releases = append(out.Releases, e.release(false))
		}
	}
	return out, true
}

func catalogue(r protocol.Request) (any, *protocol.Failure) {
	var q music.Query
	if protocol.DecodeOne(r.Payload, &q) != nil || q.Validate(r.Operation) != nil || q.ID != "" && !reference.MatchString(q.ID) {
		return fail("invalid_query")
	}
	page := strconv.Itoa(q.Page)
	var out music.Result
	ok := true
	switch r.Operation {
	case music.OpSearch:
		out, ok = list("/recherche", map[string]string{"texte": q.Text, "page": page, "langue": q.Language}, q.Page)
	case music.OpMatch:
		out, ok = list("/correspondance", map[string]string{"titre": q.Title, "artiste": q.Artist, "page": page}, q.Page)
	case music.OpSimilar:
		out, ok = list("/editions/"+q.ID+"/similaires", map[string]string{"page": page}, q.Page)
	case music.OpShelf:
		switch {
		case q.Shelf == "a-venir" && q.ID != "":
			// Selected by artist.
			out, ok = list("/artistes/"+q.ID+"/sorties", map[string]string{"depuis": q.Date}, 1)
		case q.Shelf == "nouveautes" && q.ID == "":
			// Selected by kind.
			out, ok = list("/nouveautes", map[string]string{"depuis": q.Date}, 1)
		default:
			return fail("invalid_query")
		}
		out.Pages = 1
	case music.OpRelease:
		var e edition
		if read("/editions/"+q.ID, map[string]string{"langue": q.Language}, &e) != nil || e.Ref != q.ID {
			return fail("provider_unavailable")
		}
		out = music.Result{Page: 1, Pages: 1, Releases: []music.Release{e.release(true)}}
	case music.OpLink:
		// The module recognises its own links; the host knows none.
		u, err := url.Parse(q.Link)
		id, found := "", false
		if err == nil && u.Scheme == "https" && u.Host == "musique.exemple.invalid" && u.User == nil {
			id, found = strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), "/edition/")
		}
		if !found || !reference.MatchString(id) {
			return fail("invalid_query")
		}
		out = music.Result{Page: 1, Pages: 1, ID: id}
	case music.OpProfile:
		var reply struct {
			Nom      string    `json:"nom"`
			Detail   string    `json:"detail"`
			Portrait bool      `json:"portrait"`
			Pages    int       `json:"pages"`
			Editions []edition `json:"editions"`
		}
		if read("/artistes/"+q.ID, map[string]string{"page": page}, &reply) != nil {
			return fail("provider_unavailable")
		}
		out = music.Result{Page: q.Page, Pages: max(q.Page, min(reply.Pages, 50)), Artist: &music.Artist{ID: q.ID, Name: reply.Nom, Detail: reply.Detail}}
		if reply.Portrait {
			out.Artist.ArtworkRef = visual.Prefix + "portrait/" + q.ID
		}
		for _, e := range reply.Editions {
			if reference.MatchString(e.Ref) && len(out.Releases) < 20 {
				out.Releases = append(out.Releases, e.release(false))
			}
		}
	case music.OpArtists:
		var reply struct {
			Artistes []person `json:"artistes"`
		}
		if read("/artistes", map[string]string{"nom": q.Text}, &reply) != nil {
			return fail("provider_unavailable")
		}
		out = music.Result{Page: 1, Pages: 1, Artists: people(reply.Artistes)}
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

// visualStep drives the images: a cover is read on the cover source (which
// may redirect to its declared mirror); a portrait address and its credit
// come from the catalogue, then the image from the portrait source.
func visualStep(r protocol.Request) (any, *protocol.Failure) {
	var q visual.Query
	if protocol.DecodeOne(r.Payload, &q) != nil || q.Validate() != nil {
		return fail("invalid_query")
	}
	kind, ref, _ := strings.Cut(strings.TrimPrefix(q.Ref, visual.Prefix), "/")
	if !reference.MatchString(ref) {
		return fail("invalid_query")
	}
	state := ""
	_ = json.Unmarshal(q.State, &state)
	step := func(next string, f visual.Fetch) visual.Step {
		raw, _ := json.Marshal(next)
		return visual.Step{Fetch: &f, State: raw}
	}
	switch {
	case kind == "pochette" && state == "":
		return step("face", visual.Fetch{Source: "pochettes", Path: "/editions/" + ref + "/face.jpg", Image: true}), nil
	case kind == "portrait" && state == "":
		return step("fiche", visual.Fetch{Source: "catalogue", Path: "/artistes/" + ref + "/portrait"}), nil
	case kind == "portrait" && state == "fiche" && q.Status == 200:
		var reply struct {
			Fichier string `json:"fichier"`
			Auteur  string `json:"auteur"`
			Licence string `json:"licence"`
			Page    string `json:"page"`
		}
		if json.Unmarshal(q.Body, &reply) != nil || reply.Fichier == "" {
			break
		}
		s := step("image", visual.Fetch{Source: "portraits", URL: reply.Fichier, Image: true})
		s.Credit = &visual.Credit{Author: reply.Auteur, License: reply.Licence, Page: reply.Page}
		return s, nil
	}
	return visual.Step{Missing: true}, nil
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
