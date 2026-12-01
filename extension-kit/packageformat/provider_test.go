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
	if err := f.ValidateGeneric(genericFixture(t), "0.0.105"); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*f.Manifest){
		"other adapter":   func(m *f.Manifest) { m.Adapter = "tmdb.v1" },
		"no declaration":  func(m *f.Manifest) { m.Provider = nil },
		"old core":        func(m *f.Manifest) { m.MinCore = "0.0.104" },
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
	} {
		m := genericFixture(t)
		change(&m)
		if f.ValidateGeneric(m, "0.0.105") == nil {
			t.Fatal("accepted:", name)
		}
	}
	// A module without network declares neither transport nor images.
	local := genericFixture(t)
	local.Descriptor.Services, local.Transport, local.Provider.Images = nil, nil, ""
	local.Settings.Fields = nil
	if err := f.ValidateGeneric(local, "0.0.105"); err != nil {
		t.Fatal("local module", err)
	}
	// The TMDB pilot profile refuses a generic declaration.
	tmdb := fixture()
	tmdb.CodeSHA256 = strings.Repeat("b", 64)
	if tmdb.Validate("0.0.105") != nil {
		t.Fatal("pilot fixture")
	}
	tmdb.Provider = &f.ProviderDeclaration{ID: "tmdb", Kinds: []string{"films"}}
	if tmdb.Validate("0.0.105") == nil {
		t.Fatal("pilot profile accepted a generic declaration")
	}
	// Signed and parsed with the generic validator.
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	code := append([]byte{0, 97, 115, 109, 1, 0, 0, 0}, make([]byte, 16)...)
	raw, err := f.CreateWith(genericFixture(t), code, key, f.ValidateGeneric)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.105", f.ValidateGeneric); err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.104", f.ValidateGeneric); err == nil {
		t.Fatal("older core accepted a generic package")
	}
}
