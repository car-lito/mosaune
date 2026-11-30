package main

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// A profile mixing kinds, including one no family declares.
type mixedProfileFixture struct{ peopleProviderFixture }

func (p *mixedProfileFixture) Profile(_ context.Context, _ string, id string, page int) (PersonProfile, error) {
	return PersonProfile{ID: id, Name: "Personne", Page: page, Pages: 1, Items: []ProfileItem{
		{Kind: "music", Metadata: Metadata{Title: "Album", ProviderID: "album-1"}},
		{Kind: "podcasts", Metadata: Metadata{Title: "Émission", ProviderID: "show-1"}},
		{Kind: "films", Metadata: Metadata{Title: "Film", ProviderID: "film-1"}},
	}}, nil
}

// Profile works are grouped by the kinds families declare, in family order:
// changing the declarations changes the result, undeclared kinds are dropped.
func TestProfilesFollowFamilyDeclarations(t *testing.T) {
	c, _ := testCatalog(t)
	c.providers = []MetadataProvider{&mixedProfileFixture{}}
	h, _ := handlerFor(t, c, "video,music")
	kinds := func() []string {
		t.Helper()
		r := call(t, h, "GET", "/api/v1/people/other-people/p-1", "", nil)
		var profile PersonProfile
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &profile) != nil {
			t.Fatal(r.Code, r.Body.String())
		}
		out := []string{}
		for _, w := range profile.Works {
			out = append(out, w.Kind)
		}
		return out
	}
	if got := kinds(); len(got) != 2 || got[0] != "films" || got[1] != "music" {
		t.Fatal("default family order", got)
	}
	saved := familyOrder
	t.Cleanup(func() { familyOrder = saved })
	familyOrder = []string{"music", "video"}
	if got := kinds(); len(got) != 2 || got[0] != "music" || got[1] != "films" {
		t.Fatal("declared family order ignored", got)
	}
	// Films no longer declared by any family: its works are dropped.
	familyOrder = saved
	withQueuedFamilies(t, map[string]module{
		"video": {ID: "video", Name: "Séries", Kinds: []string{"series"}},
		"music": {ID: "music", Name: "Musique", Kinds: []string{"music"}},
	})
	if got := kinds(); len(got) != 1 || got[0] != "music" {
		t.Fatal("undeclared kind kept", got)
	}
	source, err := os.ReadFile("experience.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`\[\]string\{"films", "series", "music"\}`).Match(source) {
		t.Fatal("experience.go still lists media kinds")
	}
}
