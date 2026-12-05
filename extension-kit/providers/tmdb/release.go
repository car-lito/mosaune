package tmdb

import (
	"crypto/ed25519"
	"errors"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/protocol"
	"mosaune/extensionkit/providers/official"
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
	return official.Build(GenericManifest(release), code, key, PackageProfile)
}

// StartupCheck runs the module's health check without services, network or
// credentials: it must announce the package version and the TMDB identity.
func StartupCheck(d protocol.Descriptor, code []byte) error {
	return official.StartupCheck(d, code, ProviderID)
}
