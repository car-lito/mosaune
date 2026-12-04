// Package packageformat verifies bounded signed archives before compiling code.
package packageformat

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	metadata "mosaune/extensionkit/capabilities/metadata/v1"
	"mosaune/extensionkit/configuration"
	discovery "mosaune/extensionkit/discovery/v1"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/transport"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const MaxArchive = 9 << 20
const MaxCode = 8 << 20
const HealthCapability = "system.health.v1"

type Manifest struct {
	Identifiers []metadata.IdentifierRoute `json:"identifiers,omitempty"`
	Transport   *transport.Profile         `json:"transport,omitempty"`
	Discovery   *discovery.Surface         `json:"discovery,omitempty"`
	Provider    *ProviderDeclaration       `json:"provider,omitempty"`
	Schema      int                        `json:"schema"`
	Name        string                     `json:"name"`
	Publisher   string                     `json:"publisher"`
	Description string                     `json:"description"`
	MinCore     string                     `json:"minCore"`
	Adapter     string                     `json:"adapter"`
	Descriptor  protocol.Descriptor        `json:"module"`
	Settings    configuration.Schema       `json:"settings"`
	CodeSHA256  string                     `json:"codeSha256"`
}
type Package struct {
	Manifest Manifest `json:"manifest"`
	Checksum string   `json:"checksum"`
	Code     []byte   `json:"-"`
	Archive  []byte   `json:"-"`
}

var semver = regexp.MustCompile(`^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})$`)

func Compare(a, b string) int {
	aa, bb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x, _ := strconv.Atoi(aa[i])
		y, _ := strconv.Atoi(bb[i])
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	return 0
}
func Hash(raw []byte) string { s := sha256.Sum256(raw); return hex.EncodeToString(s[:]) }

// Validator applies the rules of one host adapter profile (Manifest.Adapter)
// after the common checks. It may only narrow what the format accepts.
type Validator func(Manifest, string) error

var errIncompatible = errors.New("Paquet fournisseur incompatible avec cette version de Mosaune.")

// ValidateCommon holds the checks shared by every signed provider package:
// schema, versions, names, module descriptor, settings, declared transport
// and code digest. Adapter-specific rules belong to a Validator.
func (m Manifest) ValidateCommon(core string) error {
	if m.Schema != 1 || !semver.MatchString(core) || !semver.MatchString(m.MinCore) || Compare(m.MinCore, core) > 0 || m.Name == "" || len(m.Name) > 80 || m.Publisher == "" || len(m.Publisher) > 80 || len(m.Description) > 1000 || m.Adapter == "" || len(m.Adapter) > 64 || m.Descriptor.Validate() != nil || m.Settings.Validate() != nil {
		return errIncompatible
	}
	if m.Transport != nil && m.Transport.Validate(m.Settings) != nil {
		return errIncompatible
	}
	if len(m.CodeSHA256) != 64 {
		return errIncompatible
	}
	if _, e := hex.DecodeString(m.CodeSHA256); e != nil {
		return errIncompatible
	}
	return nil
}

// Validate applies the common checks and the TMDB pilot profile (tmdb.v1).
func (m Manifest) Validate(core string) error {
	invalid := errIncompatible
	if m.ValidateCommon(core) != nil || m.Publisher != "Mosaune" || m.Adapter != "tmdb.v1" || m.Provider != nil {
		return invalid
	}
	// The first installed adapter is TMDB. Arbitrary domains, storage schemas and
	// executable community packages are not enabled by this pilot.
	d := m.Descriptor
	if d.ID != "mosaune.tmdb-search" || len(d.Dependencies) != 0 || (len(d.Capabilities) != 3 && len(d.Capabilities) != 4) || len(d.Services) != 1 || d.Services[0].Name != "tmdb.api.v1" || len(d.Services[0].Operations) != 1 || d.Services[0].Operations[0] != "get" {
		return invalid
	}
	caps := map[string]bool{}
	for _, c := range d.Capabilities {
		caps[c] = true
	}
	if !caps["metadata.search.v1"] || !caps["metadata.video-details.v1"] || !caps[HealthCapability] {
		return invalid
	}
	if len(d.Capabilities) == 4 && (!caps["metadata.video-catalog.v1"] || Compare(m.MinCore, "0.0.43") < 0) {
		return invalid
	}
	if len(m.Identifiers) > 0 && (Compare(m.MinCore, "0.0.71") < 0 || metadata.ValidateIdentifierRoutes(m.Identifiers, m.Transport) != nil) {
		return invalid
	}
	if m.Discovery != nil {
		if Compare(m.MinCore, "0.0.52") < 0 || !caps["metadata.video-catalog.v1"] || m.Discovery.Validate([]string{"films", "series"}) != nil {
			return invalid
		}
		// Declarations may narrow this adapter's network grants, never extend them.
		for _, shelf := range m.Discovery.Shelves {
			if shelf.Selector != "kind" || !(shelf.Kind == "films" && (shelf.ID == "now_playing" || shelf.ID == "upcoming") || shelf.Kind == "series" && shelf.ID == "popular") {
				return invalid
			}
		}
	}
	if m.Transport == nil && len(m.Settings.Fields) != 1 {
		return invalid
	}
	if m.Transport != nil {
		if Compare(m.MinCore, "0.0.57") < 0 || m.Transport.Validate(m.Settings) != nil || len(m.Transport.Sources) != 3 {
			return invalid
		}
		// This adapter's existing consent covers only these three origins. A
		// manifest cannot expand a previously granted TMDB service permission.
		origins := map[string]string{"api": "api.themoviedb.org", "images": "image.tmdb.org", "trailers": "i.ytimg.com"}
		for _, s := range m.Transport.Sources {
			u, _ := url.Parse(s.BaseURL)
			if origins[s.ID] != u.Host || len(s.Redirects) != 0 || len(s.RedirectDomains) != 0 {
				return invalid
			}
			if s.ID == "api" {
				if s.Credential != "apiToken" || s.Auth != "key-or-bearer" || s.QueryKey != "api_key" || s.Format != "json" || s.IntervalMS < 300 {
					return invalid
				}
			} else if s.Auth != "" || s.Format != "image" {
				return invalid
			}
		}
	}
	f := m.Settings.Fields[0]
	if f.ID != "apiToken" || f.Type != "secret" || f.Format != "token" || f.MinLength != 20 || f.MaxLength != 2048 {
		return invalid
	}
	if len(m.CodeSHA256) != 64 {
		return invalid
	}
	if _, e := hex.DecodeString(m.CodeSHA256); e != nil {
		return invalid
	}
	return nil
}
func Parse(raw []byte, key ed25519.PublicKey, core string) (Package, error) {
	p, _, err := ParseSigned(raw, []ed25519.PublicKey{key}, core, Manifest.Validate)
	return p, err
}

// ParseSigned authenticates the manifest with one of the trusted keys (the
// index of the key that verified is returned), then applies the common checks
// and the adapter's Validator. No key, or an empty list, trusts nothing.
func ParseSigned(raw []byte, keys []ed25519.PublicKey, core string, validate Validator) (Package, int, error) {
	var p Package
	fail := errors.New("Archive fournisseur invalide, altérée ou non signée par une clé reconnue.")
	if len(raw) > MaxArchive || len(keys) == 0 || validate == nil {
		return p, -1, fail
	}
	for _, key := range keys {
		if len(key) != ed25519.PublicKeySize {
			return p, -1, fail
		}
	}
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(z.File) != 3 {
		return p, -1, fail
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		limit := 0
		switch f.Name {
		case "extension.json":
			limit = 64 << 10
		case "provider.wasm":
			limit = MaxCode
		case "signature.ed25519":
			limit = ed25519.SignatureSize
		default:
			return p, -1, fail
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(limit) || files[f.Name] != nil {
			return p, -1, fail
		}
		reader, err := f.Open()
		if err != nil {
			return p, -1, fail
		}
		data, err := io.ReadAll(io.LimitReader(reader, int64(limit+1)))
		reader.Close()
		if err != nil || len(data) > limit {
			return p, -1, fail
		}
		files[f.Name] = data
	}
	manifest := files["extension.json"]
	// Authenticate bytes before parsing the manifest or compiling any Wasm.
	signer := -1
	for i, key := range keys {
		if ed25519.Verify(key, manifest, files["signature.ed25519"]) {
			signer = i
			break
		}
	}
	if signer < 0 {
		return p, -1, fail
	}
	if protocol.DecodeOne(manifest, &p.Manifest) != nil {
		return p, -1, fail
	}
	if err := p.Manifest.ValidateCommon(core); err != nil {
		return p, -1, err
	}
	if err := validate(p.Manifest, core); err != nil {
		return p, -1, err
	}
	p.Code = files["provider.wasm"]
	if len(p.Code) < 8 || !bytes.Equal(p.Code[:8], []byte{0, 97, 115, 109, 1, 0, 0, 0}) || Hash(p.Code) != p.Manifest.CodeSHA256 {
		return Package{}, -1, fail
	}
	p.Checksum = Hash(append(append([]byte{}, manifest...), p.Code...))
	p.Archive = raw
	return p, signer, nil
}
func Create(m Manifest, code []byte, key ed25519.PrivateKey) ([]byte, error) {
	return CreateWith(m, code, key, Manifest.Validate)
}

// CreateWith signs a package for another adapter profile.
func CreateWith(m Manifest, code []byte, key ed25519.PrivateKey, validate Validator) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize || len(code) > MaxCode || validate == nil {
		return nil, errors.New("invalid key or code")
	}
	m.CodeSHA256 = Hash(code)
	if err := m.ValidateCommon(m.MinCore); err != nil {
		return nil, err
	}
	if err := validate(m, m.MinCore); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, file := range []struct {
		name string
		data []byte
	}{{"extension.json", raw}, {"provider.wasm", code}, {"signature.ed25519", ed25519.Sign(key, raw)}} {
		w, e := z.Create(file.name)
		if e != nil {
			return nil, e
		}
		if _, e = w.Write(file.data); e != nil {
			return nil, e
		}
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
