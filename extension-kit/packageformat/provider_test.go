package packageformat_test

import (
	"crypto/ed25519"
	"crypto/rand"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	f "mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"os"
	"strings"
	"testing"
)

func genericFixture(t *testing.T) f.Manifest {
	t.Helper()
	raw, err := os.ReadFile("../examples/provider/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m f.Manifest
	if err = protocol.DecodeOne(raw, &m); err != nil {
		t.Fatal(err)
	}
	m.Descriptor.Version = "1.0.0"
	m.CodeSHA256 = strings.Repeat("a", 64)
	return m
}

// The generic profile only narrows the common format: declared provider,
// films/series, the two metadata contracts, and network only through the
// bounded host service on declared sources.
func TestGenericProviderProfile(t *testing.T) {
	if err := f.ValidateGeneric(genericFixture(t), "0.0.108"); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*f.Manifest){
		"other adapter":   func(m *f.Manifest) { m.Adapter = "tmdb.v1" },
		"no declaration":  func(m *f.Manifest) { m.Provider = nil },
		"old core":        func(m *f.Manifest) { m.MinCore = "0.0.107" },
		"bad identity":    func(m *f.Manifest) { m.Provider.ID = "Exemple" },
		"music":           func(m *f.Manifest) { m.Provider.Kinds = []string{"music"} },
		"duplicate kind":  func(m *f.Manifest) { m.Provider.Kinds = []string{"films", "films"} },
		"no kind":         func(m *f.Manifest) { m.Provider.Kinds = nil },
		"plain website":   func(m *f.Manifest) { m.Provider.Website = "http://exemple.invalid" },
		"official module": func(m *f.Manifest) { m.Descriptor.ID = "mosaune.tmdb-search" },
		"dependency":      func(m *f.Manifest) { m.Descriptor.Dependencies = []string{"autre.module"} },
		"missing details": func(m *f.Manifest) {
			m.Descriptor.Capabilities = []string{f.HealthCapability, "metadata.search.v1", "metadata.video-catalog.v1"}
		},
		"other service":      func(m *f.Manifest) { m.Descriptor.Services[0].Name = "tmdb.api.v1" },
		"write operation":    func(m *f.Manifest) { m.Descriptor.Services[0].Operations = []string{"post"} },
		"service, no source": func(m *f.Manifest) { m.Transport = nil; m.Provider.Images = "" },
		"images not image":   func(m *f.Manifest) { m.Provider.Images = "catalogue" },
		"unknown images":     func(m *f.Manifest) { m.Provider.Images = "ailleurs" },
		"no service, images": func(m *f.Manifest) { m.Descriptor.Services = nil },
		"identifiers":        func(m *f.Manifest) { m.Identifiers = make([]metadata.IdentifierRoute, 1) },
		"very old core":      func(m *f.Manifest) { m.MinCore = "0.0.104" },
		// 0.0.108 declarations (E3 lot 2b).
		"catalogue undeclared": func(m *f.Manifest) {
			m.Discovery, m.Provider.Catalogue = nil, nil
		},
		"catalogue missing":         func(m *f.Manifest) { m.Descriptor.Capabilities = m.Descriptor.Capabilities[:3] },
		"unknown operation":         func(m *f.Manifest) { m.Provider.Catalogue = []string{"profile", "download"} },
		"repeated operation":        func(m *f.Manifest) { m.Provider.Catalogue = []string{"posters", "posters"} },
		"shelf by contributor":      func(m *f.Manifest) { m.Discovery.Shelves[0].Selector = "contributors" },
		"search of other kind":      func(m *f.Manifest) { m.Discovery.Search[0].Kind = "series" },
		"identifier other kind":     func(m *f.Manifest) { m.Identifiers[0].Kind = "series" },
		"identifier image source":   func(m *f.Manifest) { m.Identifiers[0].Source = "images" },
		"identifier unknown source": func(m *f.Manifest) { m.Identifiers[0].Source = "ailleurs" },
		"identifier without {id}":   func(m *f.Manifest) { m.Identifiers[0].Path = "/oeuvres/identifiants" },
		"plain watch":               func(m *f.Manifest) { m.Provider.Videos.Watch = "http://videos.exemple.invalid/voir?v=" },
		"watch fragment":            func(m *f.Manifest) { m.Provider.Videos.Watch = "https://videos.exemple.invalid/#v=" },
		// Review of 0.0.108 (#8): the key must not be able to extend the host.
		"watch, no separator":    func(m *f.Manifest) { m.Provider.Videos.Watch = "https://videos.exemple.invalid" },
		"watch, host port":       func(m *f.Manifest) { m.Provider.Videos.Watch = "https://videos.exemple.invalid:" },
		"watch, open segment":    func(m *f.Manifest) { m.Provider.Videos.Watch = "https://videos.exemple.invalid/voir" },
		"watch, query no =":      func(m *f.Manifest) { m.Provider.Videos.Watch = "https://videos.exemple.invalid/voir?v" },
		"watch, empty query":     func(m *f.Manifest) { m.Provider.Videos.Watch = "https://videos.exemple.invalid/voir?" },
		"watch, slash + query":   func(m *f.Manifest) { m.Provider.Videos.Watch = "https://videos.exemple.invalid/voir/?v=1&x/" },
		"bad video ref":          func(m *f.Manifest) { m.Provider.Videos.Ref = "V:" },
		"thumbnails json":        func(m *f.Manifest) { m.Provider.Videos.Thumbnails = "catalogue" },
		"thumbnail no key":       func(m *f.Manifest) { m.Provider.Videos.ThumbnailPath = "/vignette.jpg" },
		"thumbnail two key":      func(m *f.Manifest) { m.Provider.Videos.ThumbnailPath = "/{key}/{key}.jpg" },
		"thumbnail escape":       func(m *f.Manifest) { m.Provider.Videos.ThumbnailPath = "/../{key}.jpg" },
		"thumbnail other":        func(m *f.Manifest) { m.Provider.Videos.ThumbnailPath = "/{key}/{size}.jpg" },
		"path, no source":        func(m *f.Manifest) { m.Provider.Videos.Thumbnails = "" },
		"declarations, old core": func(m *f.Manifest) { m.MinCore = "0.0.106" },
	} {
		m := genericFixture(t)
		change(&m)
		if f.ValidateGeneric(m, "0.0.108") == nil {
			t.Fatal("accepted:", name)
		}
	}
	// A module without network declares neither transport nor images.
	local := genericFixture(t)
	local.Descriptor.Services, local.Transport, local.Provider.Images = nil, nil, ""
	local.Settings.Fields, local.Identifiers = nil, nil
	local.Provider.Videos.Thumbnails, local.Provider.Videos.ThumbnailPath = "", ""
	// Without settings either: an explicit empty schema needs 0.0.120 (#15).
	if f.ValidateGeneric(local, "0.0.120") == nil {
		t.Fatal("package without settings accepted below its minimum core")
	}
	local.MinCore = "0.0.120"
	if err := f.ValidateGeneric(local, "0.0.120"); err != nil {
		t.Fatal("local module", err)
	}
	// The 0.0.105 form (no declaration beyond search and details) stays valid.
	plain := genericFixture(t)
	plain.MinCore, plain.Discovery, plain.Identifiers = "0.0.105", nil, nil
	plain.Provider.Catalogue, plain.Provider.Videos = nil, nil
	plain.Descriptor.Capabilities = plain.Descriptor.Capabilities[:3]
	if err := f.ValidateGeneric(plain, "0.0.108"); err != nil {
		t.Fatal("0.0.105 form", err)
	}
	// The key fills a path segment or a query value.
	for _, watch := range []string{"https://videos.exemple.invalid/voir/", "https://videos.exemple.invalid/", "https://videos.exemple.invalid/voir?v=", "https://videos.exemple.invalid?v="} {
		m := genericFixture(t)
		m.Provider.Videos.Watch = watch
		if err := f.ValidateGeneric(m, "0.0.108"); err != nil {
			t.Fatal("valid watch refused:", watch, err)
		}
	}
	// Detail format version and attribution logo (0.0.110).
	shown := genericFixture(t)
	shown.MinCore, shown.Provider.DetailVersion, shown.Provider.AttributionLogo = "0.0.110", 2, "/exemple-logo.svg"
	if err := f.ValidateGeneric(shown, "0.0.110"); err != nil {
		t.Fatal("presentation", err)
	}
	for name, change := range map[string]func(*f.Manifest){
		"presentation, old core": func(m *f.Manifest) { m.MinCore = "0.0.109" },
		"negative version":       func(m *f.Manifest) { m.Provider.DetailVersion = -1 },
		"huge version":           func(m *f.Manifest) { m.Provider.DetailVersion = 1001 },
		"outside logo":           func(m *f.Manifest) { m.Provider.AttributionLogo = "https://ailleurs.invalid/logo.svg" },
		"nested logo":            func(m *f.Manifest) { m.Provider.AttributionLogo = "/assets/logo.svg" },
		"logo escape":            func(m *f.Manifest) { m.Provider.AttributionLogo = "/../logo.svg" },
		"logo format":            func(m *f.Manifest) { m.Provider.AttributionLogo = "/logo.gif" },
		"logo hidden":            func(m *f.Manifest) { m.Provider.AttributionLogo = "/.logo.svg" },
	} {
		m := shown
		p := *shown.Provider
		m.Provider = &p
		change(&m)
		if f.ValidateGeneric(m, "0.0.110") == nil {
			t.Fatal("accepted:", name)
		}
	}
	// Only profiles or only posters, without discovery.
	people := genericFixture(t)
	people.Discovery, people.Provider.Catalogue = nil, []string{"profile"}
	if err := f.ValidateGeneric(people, "0.0.108"); err != nil {
		t.Fatal("profiles only", err)
	}
	// The TMDB pilot profile refuses a generic declaration.
	tmdb := fixture()
	tmdb.CodeSHA256 = strings.Repeat("b", 64)
	if tmdb.Validate("0.0.108") != nil {
		t.Fatal("pilot fixture")
	}
	tmdb.Provider = &f.ProviderDeclaration{ID: "tmdb", Kinds: []string{"films"}}
	if tmdb.Validate("0.0.108") == nil {
		t.Fatal("pilot profile accepted a generic declaration")
	}
	// Signed and parsed with the generic validator.
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	code := append([]byte{0, 97, 115, 109, 1, 0, 0, 0}, make([]byte, 16)...)
	raw, err := f.CreateWith(genericFixture(t), code, key, f.ValidateGeneric)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.108", f.ValidateGeneric); err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.107", f.ValidateGeneric); err == nil {
		t.Fatal("older core accepted a generic package")
	}
}
