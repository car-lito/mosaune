// Package official builds the signed packages of Mosaune's approved provider
// slots (TMDB, MusicBrainz) for the generic adapter. The archive actually
// produced is read back and started before it is returned: a release never
// leaves the tool unverified. Signature trust and module ownership are
// decided by the host, not by this package.
package official

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/runtime"
	"time"
)

// Build signs m with code, then checks the produced archive: signature read
// back with the signer's key, the slot's profile, the exact official identity
// and the module's startup check.
func Build(m packageformat.Manifest, code []byte, key ed25519.PrivateKey, profile packageformat.Validator) ([]byte, error) {
	if m.Provider == nil {
		return nil, errors.New("Manifeste sans fournisseur.")
	}
	raw, err := packageformat.CreateWith(m, code, key, profile)
	if err != nil {
		return nil, err
	}
	pack, _, err := packageformat.ParseSigned(raw, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}, m.MinCore, profile)
	if err != nil {
		return nil, err
	}
	if pack.Manifest.Adapter != packageformat.GenericAdapter || pack.Manifest.Provider == nil || pack.Manifest.Descriptor.ID != m.Descriptor.ID || pack.Manifest.Provider.ID != m.Provider.ID {
		return nil, errors.New("Paquet produit incohérent.")
	}
	if err = StartupCheck(pack.Manifest.Descriptor, pack.Code, m.Provider.ID); err != nil {
		return nil, err
	}
	return raw, nil
}

// StartupCheck runs the module's health check without services, network or
// credentials: it must announce the package version and the provider identity.
func StartupCheck(d protocol.Descriptor, code []byte, provider string) error {
	failed := errors.New("Le module ne passe pas le test de démarrage (version ou identité annoncée différente).")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	limits := runtime.DefaultLimits()
	limits.Modules = 1
	engine, err := runtime.New(ctx, limits)
	if err != nil {
		return err
	}
	defer engine.Close()
	if err = engine.Load(ctx, d, code); err != nil {
		return failed
	}
	if err = engine.EnableWithProviders(d.ID, nil); err != nil {
		return failed
	}
	result, err := engine.Call(ctx, d.ID, protocol.Request{Protocol: 1, ID: "release-check", Capability: packageformat.HealthCapability, Operation: "check", Payload: json.RawMessage(`{}`)})
	var reply struct {
		Version  string `json:"version"`
		Provider string `json:"provider"`
	}
	if err != nil || result.Response.Error != nil || protocol.DecodeOne(result.Response.Result, &reply) != nil || reply.Version != d.Version || reply.Provider != provider {
		return failed
	}
	return nil
}
