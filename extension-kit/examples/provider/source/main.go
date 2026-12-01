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
	return d, nil
}

func handle(r protocol.Request) (any, *protocol.Failure) {
	switch {
	case r.Capability == "system.health.v1" && r.Operation == "check":
		return map[string]string{"version": buildVersion, "provider": providerID}, nil
	case r.Capability == metadata.SearchCapability && r.Operation == "search":
		return search(r)
	case r.Capability == video.DetailsCapability && r.Operation == "details":
		return details(r)
	}
	return fail("unsupported_operation")
}

func main() { _ = sdk.Serve(os.Stdin, os.Stdout, handle) }
