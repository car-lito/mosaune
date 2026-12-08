package main

import (
	"errors"
	"mosaune/extensionkit/authorization"
	"mosaune/extensionkit/protocol"
	"net/http"
)

func (c *catalog) extensionAuthorizationRoutes(mux *secureMux) {
	// Only host adapters with a complete revocation/commit lifecycle may expose
	// mutable grants. A registry row alone must not enable an unenforced switch.
	provider := func(w http.ResponseWriter, r *http.Request) (providerServiceAccess, bool) {
		access, ok := c.authorizationFor(r.PathValue("id"))
		if !ok {
			problem(w, 404, "Accès de cette extension non disponibles.")
		}
		return access, ok
	}
	mux.HandleFunc("GET /api/v1/extensions/{id}/authorizations", func(w http.ResponseWriter, r *http.Request) {
		// Under the lock of package changes (#24): the sources shown and the
		// revision come from the same installed package. A form never pairs
		// former destinations with the revision of an update.
		c.extensionMu.Lock()
		defer c.extensionMu.Unlock()
		access, ok := provider(w, r)
		if !ok {
			return
		}
		view, err := access.view(r.Context())
		if err != nil {
			problem(w, 500, "Autorisations indisponibles.")
			return
		}
		sendJSON(w, 200, view)
	})
	mux.HandleFunc("PUT /api/v1/extensions/{id}/authorizations", func(w http.ResponseWriter, r *http.Request) {
		// Accepted fields only (unknown fields are refused by readJSON).
		// sources: the consented sources of a generic package, exactly. It is
		// required to grant the switch of a module that declares sources: an
		// omitted list never becomes an implicit grant of every source. A
		// withdrawal needs no list (nothing is granted).
		var input struct {
			Revision *int64                        `json:"revision"`
			Granted  []protocol.ServiceRequirement `json:"granted"`
			Sources  *[]string                     `json:"sources"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		patch := authorization.Patch{Revision: input.Revision, Granted: input.Granted}
		// Resolved after reading the request, under the lock of package
		// changes and recomposition: consent applies to the current adapter (#9).
		c.extensionMu.Lock()
		defer c.extensionMu.Unlock()
		access, ok := provider(w, r)
		if !ok {
			return
		}
		if access.sources != nil && input.Sources == nil {
			if len(patch.Granted) > 0 {
				problem(w, 400, "Indiquez les sources autorisées.")
				return
			}
			none := []string{}
			input.Sources = &none
		}
		if err := access.applySources(r.Context(), patch, input.Sources); err != nil {
			switch {
			case errors.Is(err, authorization.ErrConflict), errors.Is(err, errProviderReplaced):
				problem(w, 409, err.Error())
			case errors.Is(err, authorization.ErrInvalid):
				problem(w, 400, err.Error())
			default:
				problem(w, 500, "Autorisations non enregistrées.")
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
