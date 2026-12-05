package musicbrainz

import (
	"crypto/ed25519"
	"errors"
	"mosaune/extensionkit/packageformat"
	"mosaune/extensionkit/providers/official"
)

// FirstGenericRelease is the first MusicBrainz package. Before it, MusicBrainz
// had no package: the host's adapter and the music-results component served it.
// Proposed number; the owner decides it with the official signature.
const FirstGenericRelease = "1.0.0"

// PackageProfile accepts the packages of the MusicBrainz slot: metadata.v1
// releases with exactly the official identity. There is no earlier format.
func PackageProfile(m packageformat.Manifest, core string) error {
	return packageformat.ValidateOfficialGeneric(ProviderID, ModuleID)(m, core)
}

// Release builds a signed MusicBrainz package from the compiled module of this
// source, then checks the archive actually produced (signature read back,
// official profile, startup check with the announced version and identity).
func Release(release string, code []byte, key ed25519.PrivateKey) ([]byte, error) {
	if packageformat.Compare(release, FirstGenericRelease) < 0 {
		return nil, errors.New("Le premier paquet MusicBrainz est la version 1.0.0.")
	}
	return official.Build(GenericManifest(release), code, key, PackageProfile)
}
