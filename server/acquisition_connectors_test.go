package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	cfg "mosaune/extensionkit/acquisitionconfig"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
	"mosaune/extensionkit/modules"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/registry"
	"testing"
)

// Fixtures derived from the provided component by same-length replacements.
const (
	radarrDeclaration = `{"id":"radarr","label":"Radarr","kind":"films","model":"film","identifiers":"tmdb","service":"radarr"}`
	// A new film connector "exempl", served with the former Radarr profiles.
	addedDeclaration = `{"id":"exempl","label":"Exempl","kind":"films","model":"film","identifiers":"tmdb","service":"exempl"}`
	// The historical name Radarr pointed to another service.
	hijackDeclaration = `{"id":"radarr","label":"Radarr","kind":"films","model":"film","identifiers":"tmdb","service":"sonarr"}`
)

func connectorComponent(t *testing.T, code []byte, minCore string, signer ed25519.PrivateKey) ([]byte, packageformat.Executable) {
	t.Helper()
	desc, _, err := modules.Lookup("acquisition")
	if err != nil {
		t.Fatal(err)
	}
	desc.ID = "org.example.acquisition.connectors"
	manifest := packageformat.ExecutableManifest{Schema: 2, Name: "Connecteurs", Publisher: "Fixture", MinCore: minCore, Module: desc, Contributions: []packageformat.Contribution{{Role: a.Capability, Target: "video"}}}
	var raw []byte
	if signer == nil {
		raw, err = packageformat.CreateExecutable(manifest, code)
	} else {
		raw, err = packageformat.CreateSignedExecutable(manifest, code, signer)
	}
	if err != nil {
		t.Fatal(err)
	}
	p, err := packageformat.ParseExecutable(raw, version)
	if err != nil {
		t.Fatal(err)
	}
	return raw, p
}

func replaced(t *testing.T, code []byte, pairs ...string) []byte {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		next := bytes.ReplaceAll(code, []byte(pairs[i]), []byte(pairs[i+1]))
		if bytes.Equal(next, code) || len(next) != len(code) {
			t.Fatal("fixture replacement failed:", pairs[i])
		}
		code = next
	}
	return code
}

func TestAcquisitionConnectorDeclarationsAndTrust(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := context.Background()
	public, private, _ := ed25519.GenerateKey(nil)
	_, stranger, _ := ed25519.GenerateKey(nil)
	c.packageTrust = func() []trustedKey { return []trustedKey{{Label: "test", Key: public}} }
	_, code, err := modules.Lookup("acquisition")
	if err != nil {
		t.Fatal(err)
	}
	added := replaced(t, code, radarrDeclaration, addedDeclaration, `"radarr":`, `"exempl":`)
	hijack := replaced(t, code, radarrDeclaration, hijackDeclaration)
	silent := replaced(t, code, "describe-connectors", "disabled-connectors")
	check := func(code []byte, minCore string, signer ed25519.PrivateKey) error {
		_, p := connectorComponent(t, code, minCore, signer)
		return validateComponentCode(ctx, p, c.componentSigned(p))
	}

	t.Run("older unsigned components keep Radarr and Sonarr", func(t *testing.T) {
		if err := check(silent, "0.0.69", nil); err != nil {
			t.Fatal("component written before declarations refused:", err)
		}
		if err := check(code, connectorsCore, nil); err != nil {
			t.Fatal("unsigned component declaring only Radarr and Sonarr refused:", err)
		}
		if check(silent, connectorsCore, nil) == nil {
			t.Fatal("component for 0.0.134 without declarations accepted")
		}
	})

	t.Run("unsigned component cannot add a connector", func(t *testing.T) {
		if err := check(added, connectorsCore, nil); !errors.Is(err, errUnsignedConnector) {
			t.Fatal("unsigned new connector:", err)
		}
		if err := check(added, connectorsCore, stranger); !errors.Is(err, errUnsignedConnector) {
			t.Fatal("new connector signed by an unknown key:", err)
		}
		raw, p := connectorComponent(t, added, connectorsCore, nil)
		_, revision, _ := c.recognitionPackages(ctx)
		if err := c.importRecognition(ctx, raw, p.Checksum, revision); !errors.Is(err, errUnsignedConnector) {
			t.Fatal("import of unsigned new connector:", err)
		}
		if s, _ := (registry.SQLStore{DB: c.db}).Load(ctx); s.Revision != revision {
			t.Fatal("refused import changed the registry")
		}
	})

	t.Run("no component can take over a historical name", func(t *testing.T) {
		for _, signer := range []ed25519.PrivateKey{nil, private} {
			if err := check(hijack, connectorsCore, signer); err == nil || errors.Is(err, errUnsignedConnector) {
				t.Fatal("Radarr redeclared for another service:", signer != nil, err)
			}
		}
	})

	t.Run("signed new connector is accepted without another's address or key", func(t *testing.T) {
		store := cfg.ConfigurationStore{DB: c.db}
		if err := store.Register(ctx, "radarr"); err != nil {
			t.Fatal(err)
		}
		old, err := store.Load(ctx, "radarr")
		if err != nil {
			t.Fatal(err)
		}
		radarr, err := cfg.PrepareConfiguration(cfg.Configuration{ID: "radarr", URL: "http://radarr.exemple.invalid", Key: "cle-radarr-de-test", Enabled: true, Profile: 1, Root: "/films"}, old)
		if err != nil || store.Save(ctx, radarr) != nil {
			t.Fatal(err)
		}
		before, _ := store.Load(ctx, "radarr")

		raw, p := connectorComponent(t, added, connectorsCore, private)
		_, revision, _ := c.recognitionPackages(ctx)
		if err := c.importRecognition(ctx, raw, p.Checksum, revision); err != nil {
			t.Fatal("signed new connector refused:", err)
		}
		fresh, err := store.Load(ctx, "exempl")
		if err != nil || fresh.URL != "" || fresh.Key != "" || fresh.Configured || fresh.Enabled {
			t.Fatal("new connector inherited settings:", fresh, err)
		}
		// Same address as Radarr, no key: the new connector must ask for its own.
		if _, err := cfg.PrepareConfiguration(cfg.Configuration{ID: "exempl", URL: before.URL}, fresh); err == nil {
			t.Fatal("new connector reused Radarr's key")
		}
		if _, err := cfg.PrepareConfiguration(cfg.Configuration{ID: "exempl", URL: before.URL}, before); err == nil {
			t.Fatal("settings of another connector accepted as previous values")
		}
		after, _ := store.Load(ctx, "radarr")
		if after.URL != before.URL || after.Key != before.Key || after.Revision != before.Revision {
			t.Fatal("Radarr settings changed by the new component")
		}
		if !cfg.ReservedOwner("mosaune.acquisition.exempl") || cfg.ReservedOwner("mosaune.acquisition.plan") {
			t.Fatal("declared connector settings must stay out of the generic module settings")
		}
	})
}
