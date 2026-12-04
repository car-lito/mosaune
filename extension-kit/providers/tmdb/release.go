package tmdb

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

// Official identity of the TMDB slot. Signature (official keys) and module
// ownership (provider_modules) are checked by the host, not by these names.
const (
	ProviderID = "tmdb"
	ModuleID   = "mosaune.tmdb-search"
)

// FirstGenericRelease is the first release built for the generic adapter;
// 0.4.0–0.8.0 are tmdb.v1 releases run by the host's TMDB adapter.
const FirstGenericRelease = "0.9.0"

// PackageProfile accepts the packages of the TMDB slot: the published tmdb.v1
// releases, and metadata.v1 releases with exactly the official identity.
func PackageProfile(m packageformat.Manifest, core string) error {
	if m.Adapter == packageformat.GenericAdapter {
		return packageformat.ValidateOfficialGeneric(ProviderID, ModuleID)(m, core)
	}
	return m.Validate(core)
}

// Release builds a signed metadata.v1 TMDB package from the compiled module of
// this source, then checks the archive actually produced before returning it:
// signature read back with the signer's key, official profile, and the
// module's startup check (announced version and provider identity). Earlier
// tmdb.v1 releases cannot be produced any more: this source no longer speaks
// their host service.
func Release(release string, code []byte, key ed25519.PrivateKey) ([]byte, error) {
	if packageformat.Compare(release, FirstGenericRelease) < 0 {
		return nil, errors.New("Les versions antérieures à 0.9.0 sont des paquets tmdb.v1 déjà publiés ; elles ne peuvent pas être refaites avec cette source.")
	}
	m := GenericManifest(release)
	raw, err := packageformat.CreateWith(m, code, key, PackageProfile)
	if err != nil {
		return nil, err
	}
	pack, _, err := packageformat.ParseSigned(raw, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}, m.MinCore, PackageProfile)
	if err != nil {
		return nil, err
	}
	if pack.Manifest.Adapter != packageformat.GenericAdapter || pack.Manifest.Descriptor.ID != ModuleID || pack.Manifest.Provider.ID != ProviderID {
		return nil, errors.New("Paquet produit incohérent.")
	}
	if err = StartupCheck(pack.Manifest.Descriptor, pack.Code); err != nil {
		return nil, err
	}
	return raw, nil
}

// StartupCheck runs the module's health check without services, network or
// credentials: it must announce the package version and the TMDB identity.
func StartupCheck(d protocol.Descriptor, code []byte) error {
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
	if err != nil || result.Response.Error != nil || protocol.DecodeOne(result.Response.Result, &reply) != nil || reply.Version != d.Version || reply.Provider != ProviderID {
		return failed
	}
	return nil
}
