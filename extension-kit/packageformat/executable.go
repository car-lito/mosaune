package packageformat

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mosaune/extensionkit/protocol"
	"strings"
)

// Contribution names the host contract and its target. The package reader does
// not decide which contributions the host supports or grant any permissions.
type Contribution struct {
	Role   string `json:"role"`
	Target string `json:"target"`
}

type ExecutableManifest struct {
	Schema        int                 `json:"schema"`
	Name          string              `json:"name"`
	Publisher     string              `json:"publisher"`
	Description   string              `json:"description"`
	MinCore       string              `json:"minCore"`
	Module        protocol.Descriptor `json:"module"`
	Contributions []Contribution      `json:"contributions"`
	CodeSHA256    string              `json:"codeSha256"`
}

type Executable struct {
	Manifest ExecutableManifest `json:"manifest"`
	Checksum string             `json:"checksum"`
	Code     []byte             `json:"-"`
	// Optional publisher signature over the manifest bytes (core 0.0.134).
	// Parsing never trusts it: only SignedBy, with the host's keys, does.
	manifest  []byte
	signature []byte
}

// SignedBy returns the index of the trusted key that signed this archive's
// manifest, or -1. The manifest binds the code by its digest. No key, an
// empty list or an unsigned archive trusts nothing.
func (p Executable) SignedBy(keys []ed25519.PublicKey) int {
	if len(p.signature) != ed25519.SignatureSize || len(p.manifest) == 0 {
		return -1
	}
	for i, key := range keys {
		if len(key) == ed25519.PublicKeySize && ed25519.Verify(key, p.manifest, p.signature) {
			return i
		}
	}
	return -1
}

func (m ExecutableManifest) Validate(core string) error {
	invalid := errors.New("Manifeste du module invalide ou incompatible avec cette version de Mosaune.")
	if m.Schema != 2 || !semver.MatchString(core) || !semver.MatchString(m.MinCore) || Compare(m.MinCore, core) > 0 || strings.TrimSpace(m.Name) == "" || len(m.Name) > 80 || strings.TrimSpace(m.Publisher) == "" || len(m.Publisher) > 80 || len(m.Description) > 1000 || m.Module.Validate() != nil || len(m.Contributions) == 0 || len(m.Contributions) > 16 || len(m.CodeSHA256) != 64 {
		return invalid
	}
	if _, err := hex.DecodeString(m.CodeSHA256); err != nil {
		return invalid
	}
	seen := map[Contribution]bool{}
	for _, c := range m.Contributions {
		if seen[c] || strings.TrimSpace(c.Target) == "" || len(c.Target) > 80 {
			return invalid
		}
		found := false
		for _, cap := range m.Module.Capabilities {
			if cap == c.Role {
				found = true
			}
		}
		if !found {
			return invalid
		}
		seen[c] = true
	}
	return nil
}

// ParseExecutable is for administrator-imported, UNVERIFIED executable packages.
// A local file and a repository download follow the same validation policy.
// Hashes bind preview to installation and detect damage, not publisher identity.
// No archive entry is ever extracted onto the filesystem or executed here.
func ParseExecutable(raw []byte, core string) (Executable, error) {
	var p Executable
	fail := errors.New("Archive de module invalide ou endommagée.")
	if len(raw) > MaxArchive {
		return p, fail
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) < 2 || len(z.File) > 3 {
		return p, fail
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		limit := 0
		switch f.Name {
		case "extension.json":
			limit = 64 << 10
		case "module.wasm":
			limit = MaxCode
		case "signature.ed25519":
			limit = ed25519.SignatureSize
		default:
			return p, fail
		}
		if !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(limit) || files[f.Name] != nil {
			return p, fail
		}
		r, e := f.Open()
		if e != nil {
			return p, fail
		}
		b, e := io.ReadAll(io.LimitReader(r, int64(limit+1)))
		r.Close()
		if e != nil || len(b) > limit {
			return p, fail
		}
		files[f.Name] = b
	}
	if files["extension.json"] == nil || files["module.wasm"] == nil || len(z.File) == 3 && len(files["signature.ed25519"]) != ed25519.SignatureSize {
		return p, fail
	}
	if protocol.DecodeOne(files["extension.json"], &p.Manifest) != nil {
		return p, fail
	}
	p.manifest, p.signature = files["extension.json"], files["signature.ed25519"]
	if err = p.Manifest.Validate(core); err != nil {
		return p, err
	}
	p.Code = files["module.wasm"]
	if len(p.Code) < 8 || !bytes.Equal(p.Code[:8], []byte{0, 97, 115, 109, 1, 0, 0, 0}) || Hash(p.Code) != p.Manifest.CodeSHA256 {
		return Executable{}, fail
	}
	p.Checksum = Hash(raw)
	return p, nil
}

func CreateExecutable(m ExecutableManifest, code []byte) ([]byte, error) {
	return createExecutable(m, code, nil)
}

// CreateSignedExecutable adds a publisher signature over the manifest.
func CreateSignedExecutable(m ExecutableManifest, code []byte, key ed25519.PrivateKey) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid key")
	}
	return createExecutable(m, code, key)
}

func createExecutable(m ExecutableManifest, code []byte, key ed25519.PrivateKey) ([]byte, error) {
	m.CodeSHA256 = Hash(code)
	if err := m.Validate(m.MinCore); err != nil {
		return nil, err
	}
	if len(code) > MaxCode {
		return nil, errors.New("module too large")
	}
	manifest, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	files := []struct {
		name string
		data []byte
	}{{"extension.json", manifest}, {"module.wasm", code}}
	if key != nil {
		files = append(files, struct {
			name string
			data []byte
		}{"signature.ed25519", ed25519.Sign(key, manifest)})
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range files {
		w, e := z.Create(f.name)
		if e != nil {
			return nil, e
		}
		if _, e = w.Write(f.data); e != nil {
			return nil, e
		}
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	if _, err = ParseExecutable(out.Bytes(), m.MinCore); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
