package main

import (
	"crypto/ed25519"
	"database/sql"
	"errors"
	"io"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/packageformat"
	"net/http"
	"slices"
)

func (c *catalog) packageProvider(w http.ResponseWriter, r *http.Request) metadataPackageProvider {
	p, ok := c.provider(r.PathValue("provider")).(metadataPackageProvider)
	if !ok {
		problem(w, 404, "Ce fournisseur ne propose pas de gestion de paquets.")
		return nil
	}
	return p
}

func (c *catalog) providerPackageRoutes(mux *secureMux) {
	mux.HandleFunc("GET /api/v1/provider-packages", func(w http.ResponseWriter, r *http.Request) {
		// Discovery is based on implemented contracts, never a manifest claim.
		managers := []map[string]string{}
		for _, p := range c.metadataProviders() {
			if _, ok := p.(metadataPackageProvider); ok {
				info := p.Info()
				managers = append(managers, map[string]string{"id": info.ID, "name": info.Name})
			}
		}
		sendJSON(w, 200, managers)
	})
	mux.HandleFunc("GET /api/v1/provider-packages/{provider}", func(w http.ResponseWriter, r *http.Request) {
		p := c.packageProvider(w, r)
		if p == nil {
			return
		}
		state, err := p.packageState(r.Context())
		if err != nil {
			problem(w, 500, "Paquet fournisseur illisible.")
			return
		}
		sendJSON(w, 200, state)
	})
	for _, action := range []string{"preview", "install"} {
		mux.HandleFunc("POST /api/v1/provider-packages/{provider}/"+action, func(w http.ResponseWriter, r *http.Request) {
			c.providerPackageUpload(w, r, action == "install")
		})
	}
	for _, action := range []string{"preview", "install"} {
		mux.HandleFunc("POST /api/v1/provider-package-installs/"+action, func(w http.ResponseWriter, r *http.Request) {
			c.newProviderPackageUpload(w, r, action == "install")
		})
	}
	// Package mutations read the request first, then resolve the adapter under
	// extensionMu, held until the write and the recomposition are done (#10).
	mux.HandleFunc("POST /api/v1/provider-packages/{provider}/rollback", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Checksum         string `json:"checksum"`
			PreviousChecksum string `json:"previousChecksum"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		c.extensionMu.Lock()
		defer c.extensionMu.Unlock()
		p := c.packageProvider(w, r)
		if p == nil {
			return
		}
		if err := p.rollbackPackage(r.Context(), input.Checksum, input.PreviousChecksum); err != nil {
			status := 409
			if errors.Is(err, errProviderRollbackCorrupt) {
				status = 400
			}
			extensionProblem(w, err, status)
			return
		}
		if err := c.recomposeProvider(r.Context(), r.PathValue("provider")); err != nil {
			problem(w, 500, err.Error())
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("DELETE /api/v1/provider-packages/{provider}", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Checksum string `json:"checksum"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		c.extensionMu.Lock()
		defer c.extensionMu.Unlock()
		p := c.packageProvider(w, r)
		if p == nil {
			return
		}
		if err := p.removePackage(r.Context(), input.Checksum); err != nil {
			problem(w, 409, err.Error())
			return
		}
		if err := c.recomposeProvider(r.Context(), r.PathValue("provider")); err != nil {
			problem(w, 500, err.Error())
			return
		}
		w.WriteHeader(204)
	})
}

func readProviderArchive(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, packageformat.MaxArchive))
	if err != nil {
		problem(w, 400, "Paquet illisible ou trop volumineux (9 Mio maximum).")
		return nil, false
	}
	return raw, true
}

func (c *catalog) providerPackageUpload(w http.ResponseWriter, r *http.Request, install bool) {
	raw, ok := readProviderArchive(w, r)
	if !ok {
		return
	}
	if install {
		c.extensionMu.Lock()
		defer c.extensionMu.Unlock()
	}
	p := c.packageProvider(w, r)
	if p == nil {
		return
	}
	c.packageUpload(w, r, p, raw, install, nil)
}

// newProviderPackageUpload installs a provider that no adapter serves yet: a
// package of the generic profile, signed by a trusted key, names its own
// provider. That name must not belong to an approved adapter. After a
// successful installation the provider joins the composition, paused.
func (c *catalog) newProviderPackageUpload(w http.ResponseWriter, r *http.Request, install bool) {
	raw, ok := readProviderArchive(w, r)
	if !ok {
		return
	}
	trusted := []ed25519.PublicKey{}
	for _, k := range c.providerTrust() {
		trusted = append(trusted, k.Key)
	}
	pack, _, err := packageformat.ParseSigned(raw, trusted, version, packageformat.ValidateGeneric)
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	id := pack.Manifest.Provider.ID
	if reservedProviderIDs()[id] {
		problem(w, 409, "Cet identifiant de fournisseur est réservé à un adaptateur de Mosaune.")
		return
	}
	if install {
		c.extensionMu.Lock()
		defer c.extensionMu.Unlock()
	}
	var p metadataPackageProvider
	var fresh *genericProvider
	if existing := c.provider(id); existing != nil {
		generic, ok := existing.(*genericProvider)
		if !ok {
			problem(w, 409, "Cet identifiant de fournisseur est déjà utilisé.")
			return
		}
		p = generic
	} else {
		fresh = newGenericProvider(c, id)
		p = fresh
	}
	c.packageUpload(w, r, p, raw, install, func() {
		if fresh != nil {
			c.addGenericProvider(fresh)
		}
	})
}

// packageUpload previews or installs an archive for p. Installation callers
// hold extensionMu.
func (c *catalog) packageUpload(w http.ResponseWriter, r *http.Request, p metadataPackageProvider, raw []byte, install bool, installed func()) {
	pack, err := p.parseProviderPackage(raw)
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	if !install {
		old, err := p.installedPackage(r.Context())
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			problem(w, 500, "Installation actuelle illisible.")
			return
		}
		if err == nil && packageformat.Compare(pack.Manifest.Descriptor.Version, old.Manifest.Descriptor.Version) <= 0 {
			problem(w, 409, "Une mise à jour doit avoir une version supérieure. Pour revenir en arrière, utilisez Restaurer la version précédente.")
			return
		}
		services := c.serviceViews(pack.Manifest.Descriptor)
		if servedByGeneric(pack.Manifest) {
			// The candidate's own declarations, even before it is composed, and
			// also for an approved slot whose adapter changes with this package.
			services = (&genericProvider{owner: c}).accessFor(pack.Manifest).services
			if services == nil {
				services = []extensionServiceView{}
			}
		}
		// Whether the stored consent already covers every requested service:
		// an update never grants access, a new service waits for consent.
		consentNeeded := false
		if len(pack.Manifest.Descriptor.Services) > 0 {
			state, e := (authorization.SQLStore{DB: c.db}).Read(r.Context(), pack.Manifest.Descriptor.ID)
			for _, s := range pack.Manifest.Descriptor.Services {
				for _, op := range s.Operations {
					granted := false
					for _, g := range state.Granted {
						granted = granted || (g.Name == s.Name && slices.Contains(g.Operations, op))
					}
					consentNeeded = consentNeeded || e != nil || !granted
				}
			}
			if pack.Manifest.Transport != nil && err == nil && !servedByGeneric(pack.Manifest) && networkWidened(old.Manifest, pack.Manifest) {
				consentNeeded = true
			}
		}
		// Generic packages (E3 lot 3): an update keeps the module switch and the
		// consent of sources whose destinations stay within it; the others are
		// named. A first installation starts without any consent.
		var pendingSources []string
		if servedByGeneric(pack.Manifest) && pack.Manifest.Transport != nil && !consentNeeded && (err != nil || old.Checksum == "") {
			consentNeeded = true // a consent kept after a removal never covers a reinstallation
		} else if servedByGeneric(pack.Manifest) && pack.Manifest.Transport != nil && !consentNeeded {
			stored, e := readSourceConsents(r.Context(), c.db, pack.Manifest.Descriptor.ID)
			if e != nil {
				problem(w, 500, "Autorisations indisponibles.")
				return
			}
			kept := consentedSources(stored, pack.Manifest.Transport.Sources)
			for _, s := range pack.Manifest.Transport.Sources {
				if _, ok := kept[s.ID]; !ok {
					pendingSources = append(pendingSources, s.ID)
				}
			}
			consentNeeded = len(pendingSources) > 0
		}
		provider := ""
		if pack.Manifest.Provider != nil {
			provider = pack.Manifest.Provider.ID
		}
		view := map[string]any{"package": pack, "provider": provider, "previousChecksum": old.Checksum, "previousVersion": old.Manifest.Descriptor.Version, "signer": p.packageSigner(), "services": services, "consentNeeded": consentNeeded}
		if len(pendingSources) > 0 {
			view["pendingSources"] = pendingSources
		}
		// The activation the installation would keep, by the adapter's own rule
		// (a bundled adapter replaced by its package may stay active). Absent
		// when the adapter cannot tell: the screen then announces no state.
		if a, ok := p.(packageActivationPreview); ok {
			active, e := a.packageActivation(r.Context())
			if e != nil {
				problem(w, 409, e.Error())
				return
			}
			view["activeAfterInstall"] = active
		}
		sendJSON(w, 200, view)
		return
	}
	if r.Header.Get("X-Mosaune-Package-Checksum") != pack.Checksum {
		problem(w, 409, "Le paquet a changé. Vérifiez-le de nouveau.")
		return
	}
	if err := p.installPackage(r.Context(), pack, r.Header.Get("X-Mosaune-Previous-Checksum"), false); err != nil {
		extensionProblem(w, err, 409)
		return
	}
	if installed != nil {
		installed()
	}
	if m, ok := p.(MetadataProvider); ok {
		if err := c.recomposeProvider(r.Context(), m.Info().ID); err != nil {
			problem(w, 500, err.Error())
			return
		}
	}
	sendJSON(w, 201, pack)
}
