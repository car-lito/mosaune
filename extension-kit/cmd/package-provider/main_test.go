package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"io"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/providers/musicbrainz"
	"mosaune/extensionkit/providers/tmdb"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real packaging command, with a test key in a temporary directory: the
// archive it writes is a verified metadata.v1 TMDB package; incompatible
// options, old versions, a foreign module and an existing archive are refused
// without writing anything.
func TestPackageProviderBuildsGenericRelease(t *testing.T) {
	code := "../../providers/tmdb/module-0.9.0.wasm"
	if _, err := os.Stat(code); err != nil {
		t.Fatal("build the TMDB module first (node scripts/project.mjs check)", err)
	}
	dir := t.TempDir()
	key, public, out := filepath.Join(dir, "test.key"), filepath.Join(dir, "test.pub"), filepath.Join(dir, "tmdb-0.9.0.mosaune.zip")
	base := []string{"-key", key, "-public", public, "-create-key", "-code", code}
	if err := run(append(base, "-version", "0.9.0", "-out", out), io.Discard); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	pubRaw, _ := os.ReadFile(public)
	pub, _ := base64.StdEncoding.DecodeString(string(pubRaw))
	pack, _, err := packageformat.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.110", tmdb.PackageProfile)
	if err != nil {
		t.Fatal(err)
	}
	m := pack.Manifest
	if m.Adapter != packageformat.GenericAdapter || m.Descriptor.ID != tmdb.ModuleID || m.Descriptor.Version != "0.9.0" || m.Provider.ID != "tmdb" ||
		len(m.Descriptor.Services) != 1 || m.Descriptor.Services[0].Name != packageformat.HTTPService || m.Transport == nil || m.Discovery == nil || len(m.Identifiers) != 1 || m.Provider.Videos == nil {
		t.Fatalf("produced manifest %+v", m)
	}
	// The community profile still refuses the official identity.
	if _, _, err = packageformat.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.110", packageformat.ValidateGeneric); err == nil {
		t.Fatal("official package accepted by the community profile")
	}

	refused := map[string][]string{
		"existing archive":   append(base, "-version", "0.9.0", "-out", out),
		"tmdb.v1 option":     append(base, "-version", "0.9.1", "-transport", "-out", filepath.Join(dir, "a.zip")),
		"discovery option":   append(base, "-version", "0.9.1", "-discovery", "x.json", "-out", filepath.Join(dir, "b.zip")),
		"identifiers option": append(base, "-version", "0.9.1", "-identifiers", "-out", filepath.Join(dir, "c.zip")),
		"old version":        append(base, "-version", "0.8.1", "-out", filepath.Join(dir, "d.zip")),
		"version mismatch":   append(base, "-version", "0.9.1", "-out", filepath.Join(dir, "e.zip")),
		"foreign module":     {"-key", key, "-public", public, "-code", "../../providers/tmdb/module-essai.wasm", "-version", "0.9.0", "-out", filepath.Join(dir, "f.zip")},
	}
	for name, args := range refused {
		if err := run(args, io.Discard); err == nil {
			t.Fatal("accepted:", name)
		}
	}
	if after, _ := os.ReadFile(out); !bytes.Equal(after, raw) {
		t.Fatal("published archive overwritten")
	}
	for _, name := range []string{"a.zip", "b.zip", "c.zip", "d.zip", "e.zip", "f.zip"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Fatal("archive written after a refusal:", name)
		}
	}
	// Another key than the pinned public key is refused.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	otherKey := filepath.Join(dir, "other.key")
	_ = os.WriteFile(otherKey, []byte(base64.StdEncoding.EncodeToString(other)), 0600)
	if err := run([]string{"-key", otherKey, "-public", public, "-code", code, "-version", "0.9.0", "-out", filepath.Join(dir, "g.zip")}, io.Discard); err == nil || !strings.Contains(err.Error(), "public key differs") {
		t.Fatal("other key accepted", err)
	}
}

// The same command builds the MusicBrainz package (-provider musicbrainz):
// a verified metadata.v1 package with the official identity, no setting and
// the declared sources. Earlier versions, the test-identity module, a module
// of another version and an unknown provider are refused without writing.
func TestPackageProviderBuildsMusicBrainzRelease(t *testing.T) {
	code := "../../providers/musicbrainz/module-1.0.0.wasm"
	if _, err := os.Stat(code); err != nil {
		t.Fatal("build the MusicBrainz module first (node scripts/project.mjs check)", err)
	}
	dir := t.TempDir()
	key, public, out := filepath.Join(dir, "test.key"), filepath.Join(dir, "test.pub"), filepath.Join(dir, "musicbrainz-1.0.0.mosaune.zip")
	base := []string{"-provider", "musicbrainz", "-key", key, "-public", public, "-create-key", "-code", code}
	if err := run(append(base, "-version", "1.0.0", "-out", out), io.Discard); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	pubRaw, _ := os.ReadFile(public)
	pub, _ := base64.StdEncoding.DecodeString(string(pubRaw))
	pack, _, err := packageformat.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.122", musicbrainz.PackageProfile)
	if err != nil {
		t.Fatal(err)
	}
	m := pack.Manifest
	if m.Adapter != packageformat.GenericAdapter || m.Descriptor.ID != musicbrainz.ModuleID || m.Descriptor.Version != "1.0.0" || m.Provider.ID != "musicbrainz" || len(m.Settings.Fields) != 0 || m.Transport == nil || len(m.Transport.Sources) != 6 {
		t.Fatalf("produced manifest %+v", m)
	}
	// An older core, the community profile and the TMDB slot refuse it.
	if _, _, err = packageformat.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.121", musicbrainz.PackageProfile); err == nil {
		t.Fatal("accepted by an older core")
	}
	for name, profile := range map[string]packageformat.Validator{"community": packageformat.ValidateGeneric, "tmdb": tmdb.PackageProfile} {
		if _, _, err = packageformat.ParseSigned(raw, []ed25519.PublicKey{pub}, "0.0.122", profile); err == nil {
			t.Fatal("accepted by the profile", name)
		}
	}
	refused := map[string][]string{
		"existing archive": append(base, "-version", "1.0.0", "-out", out),
		"old version":      append(base, "-version", "0.9.0", "-out", filepath.Join(dir, "a.zip")),
		"version mismatch": append(base, "-version", "1.0.1", "-out", filepath.Join(dir, "b.zip")),
		"test identity":    {"-provider", "musicbrainz", "-key", key, "-public", public, "-code", "../../providers/musicbrainz/module-essai.wasm", "-version", "1.0.0", "-out", filepath.Join(dir, "c.zip")},
		"unknown provider": {"-provider", "autre", "-key", key, "-public", public, "-code", code, "-version", "1.0.0", "-out", filepath.Join(dir, "d.zip")},
	}
	for name, args := range refused {
		if err := run(args, io.Discard); err == nil {
			t.Fatal("accepted:", name)
		}
	}
	if after, _ := os.ReadFile(out); !bytes.Equal(after, raw) {
		t.Fatal("published archive overwritten")
	}
	for _, name := range []string{"a.zip", "b.zip", "c.zip", "d.zip"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Fatal("archive written after a refusal:", name)
		}
	}
}