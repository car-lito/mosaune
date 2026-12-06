package main

import (
	"crypto/ed25519"
	"mosaune/extensionkit/packageformat"
	mb "mosaune/extensionkit/providers/musicbrainz"
	"mosaune/extensionkit/providers/tmdb"
	"mosaune/resources"
)

// officialRelease is an officially signed package of an official provider
// slot, supplied with Mosaune (E3, Refs #3). It is only offered in the
// bundled repository: installing it is the administrator's explicit
// migration, through the slot's normal preview and installation. Nothing
// installs it, and no installation is changed, at start-up.
type officialRelease struct {
	path    string
	raw     []byte
	profile packageformat.Validator
}

func officialReleases() []officialRelease {
	return []officialRelease{
		{"packages/tmdb-0.9.0.mosaune.zip", resources.OfficialTMDB, tmdb.PackageProfile},
		{"packages/musicbrainz-1.0.0.mosaune.zip", resources.OfficialMusicBrainz, mb.PackageProfile},
	}
}

// parse authenticates the release with the official key only (a test key
// added to the slots' trust never applies here) and the slot's profile.
func (r officialRelease) parse() (packageformat.Package, error) {
	p, _, err := packageformat.ParseSigned(r.raw, []ed25519.PublicKey{trustedProviderKey()}, version, r.profile)
	return p, err
}
