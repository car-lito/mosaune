// Demonstration provider for E3: a fictional source, never a real service.
// The module runs through the host's generic adapter (metadata.v1): it reads
// the fictional catalogue only through the declared host service
// metadata.http.v1 and returns the versioned metadata contracts. It has no
// database, files, credentials or direct network access.
package main

import (
	"encoding/json"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	video "mosaune/extensionkit/capabilities/video/v1"
	catalog "mosaune/extensionkit/capabilities/videocatalog/v1"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/sdk"
	"os"
	"regexp"
	"strconv"
)

// Set per release with -ldflags "-X main.buildVersion=…". providerID can be
// changed the same way (-X main.providerID=…) for tests of a second provider.
var buildVersion = "1.0.0"

var providerID = "exemple"

// References of the fictional catalogue; checked before building a path.
var reference = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func fail(code string) (any, *protocol.Failure) {
	return nil, &protocol.Failure{Code: code, Message: "Source d’exemple indisponible."}
}

func read(path string, query map[string]string, out any) error {
	data, err := sdk.ReadService("metadata.http.v1", "get", map[string]any{"source": "catalogue", "path": path, "query": query})
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func search(r protocol.Request) (any, *protocol.Failure) {
	var q metadata.Query
	if protocol.DecodeOne(r.Payload, &q) != nil || q.Validate() != nil || q.Kind != "films" {
		return fail("invalid_query")
	}
	query := map[string]string{"titre": q.Title}
	if q.Year > 0 {
		query["annee"] = strconv.Itoa(q.Year)
	}
	if q.Language != "" {
		query["langue"] = q.Language
	}
	var reply struct {
		Resultats []struct {
			Ref           string `json:"ref"`
			Titre         string `json:"titre"`
			TitreOriginal string `json:"titreOriginal"`
			Annee         int    `json:"annee"`
			Resume        string `json:"resume"`
		} `json:"resultats"`
	}
	if read("/recherche", query, &reply) != nil {
		return fail("provider_unavailable")
	}
	result := metadata.SearchResult{Items: []metadata.Candidate{}}
	for _, item := range reply.Resultats {
		if !reference.MatchString(item.Ref) || len(result.Items) == 20 {
			continue
		}
		result.Items = append(result.Items, metadata.Candidate{ID: item.Ref, Title: item.Titre, OriginalTitle: item.TitreOriginal, Year: item.Annee, Overview: item.Resume})
	}
	return result, nil
}

func details(r protocol.Request) (any, *protocol.Failure) {
	var s video.Selection
	if protocol.DecodeOne(r.Payload, &s) != nil || s.Validate() != nil || s.Kind != "films" || !reference.MatchString(s.ID) {
		return fail("invalid_selection")
	}
	var work struct {
		Titre        string   `json:"titre"`
		Annee        int      `json:"annee"`
		Resume       string   `json:"resume"`
		Affiche      string   `json:"affiche"`
		Genres       []string `json:"genres"`
		Duree        int      `json:"duree"`
		Participants []struct {
			Ref      string `json:"ref"`
			Nom      string `json:"nom"`
			Role     string `json:"role"`
			Portrait string `json:"portrait"`
		} `json:"participants"`
		Videos []struct {
			Nom    string `json:"nom"`
			Cle    string `json:"cle"`
			Langue string `json:"langue"`
		} `json:"videos"`
	}
	if read("/oeuvres/"+s.ID, map[string]string{"langue": s.Language}, &work) != nil {
		return fail("provider_unavailable")
	}
	d := video.Details{Title: work.Titre, Year: work.Annee, Overview: work.Resume, ArtworkRef: work.Affiche, Genres: work.Genres, Runtime: work.Duree}
	for _, p := range work.Participants {
		if len(d.Contributors) == 10 {
			break
		}
		d.Contributors = append(d.Contributors, video.Contributor{ID: p.Ref, Name: p.Nom, Role: p.Role, Image: p.Portrait})
		d.Cast = append(d.Cast, p.Nom)
	}
	// Video links in the form declared by the manifest (provider.videos).
	for _, v := range work.Videos {
		if !videoKey.MatchString(v.Cle) || len(d.Trailers) == 4 {
			continue
		}
		d.Trailers = append(d.Trailers, video.Trailer{Name: v.Nom, URL: watch + v.Cle, Language: v.Langue, Thumbnail: "ve:" + v.Cle})
	}
	return d, nil
}

const watch = "https://videos.exemple.invalid/voir?v="

var videoKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type light struct {
	Ref     string `json:"ref"`
	Titre   string `json:"titre"`
	Annee   int    `json:"annee"`
	Resume  string `json:"resume"`
	Affiche string `json:"affiche"`
	Sortie  string `json:"sortie"`
}

func (l light) item() catalog.Item {
	return catalog.Item{ID: l.Ref, Kind: "films", Title: l.Titre, Year: l.Annee, Overview: l.Resume, ArtworkRef: l.Affiche, ReleaseDate: l.Sortie}
}

// catalogue serves the operations declared by the manifest: discovery
// (search and similar works), the "a-l-affiche" shelf, people and posters.
func catalogue(r protocol.Request) (any, *protocol.Failure) {
	var q catalog.Query
	if protocol.DecodeOne(r.Payload, &q) != nil || q.Validate(r.Operation) != nil || q.ID != "" && !reference.MatchString(q.ID) {
		return fail("invalid_query")
	}
	out := catalog.Result{Items: []catalog.Item{}, Page: q.Page, Pages: 1}
	language := map[string]string{"langue": q.Language}
	switch r.Operation {
	case "discover", "shelf":
		path, query := "/decouverte", map[string]string{"langue": q.Language, "page": strconv.Itoa(q.Page), "texte": q.Text}
		if q.ID != "" {
			path, query = "/oeuvres/"+q.ID+"/similaires", map[string]string{"langue": q.Language, "page": strconv.Itoa(q.Page)}
		}
		if r.Operation == "shelf" {
			if q.Shelf != "a-l-affiche" {
				return fail("invalid_query")
			}
			path, query = "/selections/a-l-affiche", map[string]string{"langue": q.Language, "region": q.Region}
		}
		var reply struct {
			Oeuvres []light `json:"oeuvres"`
			Pages   int     `json:"pages"`
		}
		if read(path, query, &reply) != nil {
			return fail("provider_unavailable")
		}
		if r.Operation == "discover" && reply.Pages > 0 {
			out.Pages = min(reply.Pages, 50)
		}
		for _, l := range reply.Oeuvres {
			if reference.MatchString(l.Ref) && len(out.Items) < 20 {
				out.Items = append(out.Items, l.item())
			}
		}
	case "profile":
		var reply struct {
			Nom        string  `json:"nom"`
			Biographie string  `json:"biographie"`
			Naissance  string  `json:"naissance"`
			Portrait   string  `json:"portrait"`
			Oeuvres    []light `json:"oeuvres"`
		}
		if read("/personnes/"+q.ID, language, &reply) != nil {
			return fail("provider_unavailable")
		}
		out.Person = &catalog.Person{ID: q.ID, Name: reply.Nom, Biography: reply.Biographie, Detail: reply.Naissance, ArtworkRef: reply.Portrait}
		for _, l := range reply.Oeuvres {
			if reference.MatchString(l.Ref) && len(out.Items) < 20 {
				out.Items = append(out.Items, l.item())
			}
		}
	case "posters":
		var reply struct {
			Affiches []struct {
				Chemin  string `json:"chemin"`
				Langue  string `json:"langue"`
				Largeur int    `json:"largeur"`
				Hauteur int    `json:"hauteur"`
			} `json:"affiches"`
		}
		if read("/oeuvres/"+q.ID+"/affiches", language, &reply) != nil {
			return fail("provider_unavailable")
		}
		for _, a := range reply.Affiches {
			out.Posters = append(out.Posters, catalog.Poster{Ref: a.Chemin, Language: a.Langue, Width: a.Largeur, Height: a.Hauteur})
		}
	}
	if out.Validate(r.Operation, q) != nil {
		return fail("invalid_result")
	}
	return out, nil
}

func handle(r protocol.Request) (any, *protocol.Failure) {
	switch {
	case r.Capability == "system.health.v1" && r.Operation == "check":
		return map[string]string{"version": buildVersion, "provider": providerID}, nil
	case r.Capability == metadata.SearchCapability && r.Operation == "search":
		return search(r)
	case r.Capability == video.DetailsCapability && r.Operation == "details":
		return details(r)
	case r.Capability == catalog.Capability:
		return catalogue(r)
	}
	return fail("unsupported_operation")
}

func main() { _ = sdk.Serve(os.Stdin, os.Stdout, handle) }
