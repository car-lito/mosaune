package main

import (
	"context"
	bundled "mosaune/extensionkit/providers/tmdb"
)

// Official TMDB migration (E3 lot 2b, Refs #3). The TMDB slot accepts the
// published tmdb.v1 releases (0.4.0–0.8.0, run by the host's TMDB adapter)
// and metadata.v1 releases (0.9.0 and later, run by the generic adapter).
// A metadata.v1 release is accepted only when it is:
//   - signed by an official key (never a community key);
//   - of exactly the official identity (provider tmdb, module
//     mosaune.tmdb-search; packageformat.ValidateOfficialGeneric);
//   - for the module owned by the TMDB slot (provider_modules, claimModule).
//
// The migration is an ordinary update: never automatic, never a reinstall of a
// removed package, and the previous release stays restorable. Choices stored
// for the slot are kept (activation, provider state, settings and key, all
// under the same module identity). Network consent is per service: the
// tmdb.v1 consent covers tmdb.api.v1, whose requests the host checked one by
// one; metadata.http.v1 lets the module choose paths on the declared sources.
// It is a wider access, so it is never derived from the old consent: after
// the update the module waits for the administrator's consent (Register keeps
// only the services still requested), and the same holds after a restoration.

// tmdbSlotGeneric reports whether the installed TMDB package runs on the
// generic adapter. An absent or unreadable package keeps the TMDB adapter,
// which reports it; no package is ever run by the other adapter.
func tmdbSlotGeneric(c *catalog) bool {
	_, generic := tmdbSlotPackage(c)
	return generic
}

// tmdbSlotPackage returns the stored package's checksum and whether it runs
// on the generic adapter.
func tmdbSlotPackage(c *catalog) (string, bool) {
	h := providerPackageHost{db: c.db, provider: bundled.ProviderID, validate: bundled.PackageProfile, keys: c.officialKeys}
	pack, err := h.installed(context.Background())
	if err != nil {
		return "", false
	}
	return pack.Checksum, servedByGeneric(pack.Manifest)
}

func newTMDBGeneric(c *catalog) *genericProvider {
	p := newGenericProvider(c, bundled.ProviderID)
	p.validate, p.keys, p.repositoryIDs = bundled.PackageProfile, c.officialKeys, []string{bundled.ModuleID}
	return p
}
