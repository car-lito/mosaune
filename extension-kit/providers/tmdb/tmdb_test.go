package tmdb

import (
	"mosaune/extensionkit/packageformat"
	"strings"
	"testing"
)

// The ported module is fully described by generic declarations. Under its
// official identity it is refused by the community profile: only the
// controlled official migration may accept mosaune.tmdb-search.
func TestGenericManifest(t *testing.T) {
	m := GenericManifest("0.9.0")
	m.CodeSHA256 = strings.Repeat("a", 64)
	if err := packageformat.ValidateGeneric(m, "0.0.110"); err == nil {
		t.Fatal("official identity accepted by the community profile")
	}
	// The TMDB slot profile accepts exactly the official identity.
	if err := PackageProfile(m, "0.0.110"); err != nil {
		t.Fatal("official release refused by the slot profile", err)
	}
	for name, change := range map[string]func(*packageformat.Manifest){
		"other module":   func(m *packageformat.Manifest) { m.Descriptor.ID = "mosaune.autre" },
		"other provider": func(m *packageformat.Manifest) { m.Provider.ID = "tmdb2" },
		"community id":   func(m *packageformat.Manifest) { m.Descriptor.ID = "org.exemple.tmdb" },
	} {
		c := GenericManifest("0.9.0")
		c.CodeSHA256 = m.CodeSHA256
		change(&c)
		if PackageProfile(c, "0.0.110") == nil {
			t.Fatal("slot profile accepted:", name)
		}
	}
	m.Provider.ID, m.Descriptor.ID = "tmdb-essai", "org.essai.tmdb"
	if err := packageformat.ValidateGeneric(m, "0.0.110"); err != nil {
		t.Fatal(err)
	}
	// Same declarations as the tmdb.v1 releases run by the host adapter.
	if m.Transport.Sources[0].ID != "api" || len(m.Identifiers) != 1 || m.Identifiers[0].Namespace != "tvdb" {
		t.Fatal("transport or identifiers differ", m.Transport, m.Identifiers)
	}
	shelves := []string{}
	for _, s := range m.Discovery.Shelves {
		shelves = append(shelves, s.Kind+"/"+s.ID)
	}
	if strings.Join(shelves, ",") != "films/now_playing,films/upcoming,series/popular" {
		t.Fatal("shelves", shelves)
	}
	if v := m.Provider.Videos; v.Watch != "https://www.youtube.com/watch?v=" || v.Ref != "yt" || v.ThumbnailPath != "/{key}/hqdefault.jpg" {
		t.Fatal("video links", v)
	}
}
