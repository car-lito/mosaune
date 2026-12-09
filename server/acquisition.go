package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	a "mosaune/extensionkit/acquisitionconfig"
	policy "mosaune/extensionkit/capabilities/acquisition/v1"
	"mosaune/extensionkit/configuration"
	"net/http"
	"time"
)

func migrateRequests(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v >= 6 {
		return nil
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, e = tx.Exec(`CREATE TABLE IF NOT EXISTS acquisition_settings(id TEXT PRIMARY KEY,data TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS acquisition_requests(id TEXT PRIMARY KEY,work_id TEXT NOT NULL REFERENCES works(id),season INTEGER NOT NULL,data TEXT NOT NULL,UNIQUE(work_id,season));
 PRAGMA user_version=6;`)
	if e != nil {
		return e
	}
	return tx.Commit()
}
func validChoices(cfg arrConfig, opt arrOptions) bool {
	p, r := false, false
	for _, x := range opt.Profiles {
		p = p || x.ID == cfg.Profile
	}
	for _, x := range opt.Roots {
		r = r || x.Path == cfg.Root
	}
	return p && r
}

// requestLibrary returns the Mosaune folder of a connector, which must hold
// the media kind the connector serves.
func (c *catalog) requestLibrary(ctx context.Context, cfg arrConfig, kind string) (library, error) {
	var l library
	err := c.db.QueryRowContext(ctx, `SELECT id,name,path,kind FROM libraries WHERE id=?`, cfg.Library).Scan(&l.ID, &l.Name, &l.Path, &l.Kind)
	if err != nil || kind == "" || l.Kind != kind {
		return l, errors.New("Choisissez un dossier Mosaune correspondant à ce type de média.")
	}
	return l, nil
}

type acquisitionRequest struct {
	Root       string  `json:"root,omitempty"`
	ID         string  `json:"id"`
	WorkID     string  `json:"workId"`
	Title      string  `json:"title"`
	Kind       string  `json:"kind"`
	Connector  string  `json:"connector"`
	Endpoint   string  `json:"endpoint"`
	Library    string  `json:"library"`
	Season     int     `json:"season"`
	ExternalID int     `json:"externalId"`
	RemoteID   int     `json:"remoteId"`
	State      string  `json:"state"`
	Message    string  `json:"message"`
	Created    int64   `json:"created"`
	Updated    int64   `json:"updated"`
	Imported   int     `json:"imported"`
	Total      int     `json:"total"`
	Local      int     `json:"local"`
	Progress   float64 `json:"progress"`
	Uncertain  bool    `json:"uncertain"`
}

func (c *catalog) requests(ctx context.Context) ([]acquisitionRequest, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT data FROM acquisition_requests ORDER BY rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []acquisitionRequest{}
	for rows.Next() {
		var b string
		var v acquisitionRequest
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &v); err != nil {
			return nil, err
		}
		if canLibrary(ctx, v.Library, v.Kind, "view") {
			if u := viewer(ctx); u != nil && !u.Admin {
				v.Endpoint = ""
				v.Root = ""
			}
			result = append(result, v)
		}
	}
	return result, rows.Err()
}
func (c *catalog) saveRequest(ctx context.Context, v acquisitionRequest) error {
	v.Updated = time.Now().Unix()
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = c.db.ExecContext(ctx, `INSERT INTO acquisition_requests(id,work_id,season,data) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, v.ID, v.WorkID, v.Season, b)
	return err
}

type requestInput struct {
	WorkID       string `json:"workId"`
	Season       int    `json:"season"`
	Confirmation string `json:"confirmation"`
}
type requestPreview struct {
	Title        string `json:"title"`
	Connector    string `json:"connector"`
	Root         string `json:"root"`
	Profile      string `json:"profile"`
	Library      string `json:"library"`
	Existing     bool   `json:"existing"`
	Seasons      []int  `json:"seasons"`
	Confirmation string `json:"confirmation"`
}

// previewRequest runs within the caller's session and requestMu (#25): cfg is
// the one snapshot of the active connector the caller resolved and authorized,
// used unchanged for the preview, the confirmation and the submission; it is
// never read again here. Which kinds take a season is the acquisition
// component's rule (PreviewQuery.Validate, enforced by its "plan" operation).
func (c *catalog) previewRequest(ctx context.Context, in requestInput, w discoveryWork, d policy.ConnectorDeclaration, cfg arrConfig) (requestPreview, arrConfig, arrObject, int, error) {
	var p requestPreview
	var obj arrObject
	var external int
	if in.Season < -1 || in.Season > 1000 || cfg.ID != d.ID {
		return p, cfg, obj, 0, errors.New("Œuvre ou saison invalide.")
	}
	probe := arrClient{arrConfig{owner: c}}
	if s, ok := ctx.Value(acquisitionSessionKey{}).(*acquisitionSession); !ok || s.owner != c {
		return p, cfg, obj, 0, errors.New("Session de demandes absente.")
	}
	query := previewQuery(d, in.Season)
	plan, err := probe.previewPlan(ctx, query)
	if err != nil {
		return p, cfg, obj, 0, err
	}
	if plan.Connector != d.ID {
		return p, cfg, obj, 0, errors.New("Le composant de demandes propose un autre connecteur que celui activé.")
	}
	if !cfg.Enabled || !cfg.Configured {
		return p, cfg, obj, 0, errors.New("Activez ce service dans Réglages → Téléchargements.")
	}
	l, err := c.requestLibrary(ctx, cfg, d.Kind)
	if err != nil {
		return p, cfg, obj, 0, err
	}
	resolver, ok := c.provider(w.Metadata.Provider).(MetadataIdentifierProvider)
	if !ok {
		return p, cfg, obj, 0, errors.New("Ce fournisseur ne fournit pas encore les identifiants nécessaires aux demandes.")
	}
	external, err = acquisitionIdentifierIn(ctx, resolver, c.credential(ctx, w.Metadata.Provider), d.Identifiers, w.Kind, w.Metadata.ProviderID)
	if err != nil {
		return p, cfg, obj, 0, err
	}
	client := arrClient{cfg}
	cfg.planChecksum = ctx.Value(acquisitionSessionKey{}).(*acquisitionSession).checksum
	obj, opt, existing, err := client.previewResource(ctx, query, plan, external)
	if err != nil {
		return p, cfg, obj, 0, err
	}
	destination, err := plan.Project(query, existing, policy.Bindings{Root: cfg.Root, Profile: cfg.Profile}, obj, opt.Profiles)
	if err != nil {
		return p, cfg, obj, 0, err
	}
	p = requestPreview{Title: w.Metadata.Title, Connector: cfg.ID, Root: destination.Root, Profile: destination.Profile, Library: l.Name, Existing: existing, Seasons: destination.Seasons}
	// The confirmation describes the exact destination and scope. Re-read before
	// submitting, rejecting a changed configuration instead of using stale UI data.
	b, _ := json.Marshal([]any{cfg, cfg.revision, cfg.planChecksum, in.WorkID, in.Season, external, number(obj["id"]), p})
	sum := sha256.Sum256(b)
	p.Confirmation = hex.EncodeToString(sum[:])
	return p, cfg, obj, external, nil
}
func acquisitionRoutes(mux *secureMux, c *catalog, allowed func(string) bool) {
	guard := func(w http.ResponseWriter, r *http.Request) bool {
		for _, kind := range acquisitionKinds {
			if allowed(kind) {
				return true
			}
		}
		http.NotFound(w, r)
		return false
	}
	// Only the connectors declared by the active request component are listed.
	mux.HandleFunc("GET /api/v1/acquisition/settings", func(w http.ResponseWriter, r *http.Request) {
		if !guard(w, r) {
			return
		}
		ctx, done, err := (arrClient{arrConfig{owner: c}}).openSession(r.Context())
		defer done()
		result := []acquisitionSettingsView{}
		// Without an active component nothing is declared: an empty list. A
		// declaration refused at run time (signature, format) is reported.
		if errors.Is(err, errAcquisitionUnavailable) {
			sendJSON(w, 200, result)
			return
		}
		if err != nil {
			problem(w, 409, err.Error())
			return
		}
		for _, d := range ctx.Value(acquisitionSessionKey{}).(*acquisitionSession).connectors {
			if allowed(d.Kind) {
				result = append(result, c.acquisitionSettings(ctx, d))
			}
		}
		sendJSON(w, 200, result)
	})
	for _, route := range []string{"POST /api/v1/acquisition/test", "PUT /api/v1/acquisition/settings"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			if !guard(w, r) {
				return
			}
			var input struct {
				arrConfig
				FormRevision string `json:"formRevision"`
			}
			if !readJSON(w, r, &input) {
				return
			}
			// The connector must be declared by the active component before its
			// stored settings are read, compared or written.
			ctx, done, d, err := c.sessionConnector(r.Context(), input.ID, allowed)
			defer done()
			if errors.Is(err, errUndeclaredConnector) {
				problem(w, 404, err.Error())
				return
			}
			if err != nil {
				problem(w, 400, err.Error())
				return
			}
			if !c.requestMu.TryLock() {
				problem(w, 409, "Une vérification est en cours. Réessayez dans un instant.")
				return
			}
			defer c.requestMu.Unlock()
			cfg, err := c.configInput(ctx, input.arrConfig)
			if err != nil {
				problem(w, 400, err.Error())
				return
			}
			client := arrClient{cfg}
			form, revision, err := client.settingsForm(ctx)
			if err != nil {
				problem(w, 400, err.Error())
				return
			}
			if input.FormRevision == "" || input.FormRevision != revision {
				problem(w, 409, "Le formulaire a changé. Rechargez les réglages du connecteur.")
				return
			}
			if err = form.ValidateConnection(cfg.URL, cfg.Key); err != nil {
				problem(w, 400, err.Error())
				return
			}
			opt, err := client.options(ctx)
			if err != nil {
				problem(w, 400, err.Error())
				return
			}
			if r.Method == "PUT" {
				if !validChoices(cfg, opt) {
					problem(w, 400, "Choisissez un profil et un dossier proposés par le service.")
					return
				}
				if _, err = c.requestLibrary(ctx, cfg, d.Kind); err != nil {
					problem(w, 400, err.Error())
					return
				}
				// At most one active connector per kind: the administrator pauses
				// the current one first. Writes of "enabled" hold requestMu.
				if cfg.Enabled {
					other, err := c.otherActiveConnector(ctx, d)
					if err != nil {
						problem(w, 500, "Réglages indisponibles.")
						return
					}
					if other != "" {
						problem(w, 409, "« "+other+" » sert déjà ce type de média. Mettez-le en pause avant d’activer ce connecteur.")
						return
					}
				}
				if ctx.Err() != nil {
					problem(w, 409, "Le composant a été désactivé. Rechargez les réglages.")
					return
				}
				err = c.saveAcquisitionConfiguration(ctx, &cfg)
				if err != nil {
					if errors.Is(err, configuration.ErrConflict) {
						problem(w, 409, "Les réglages ont changé. Rechargez le formulaire.")
					} else {
						problem(w, 500, "Réglages non enregistrés.")
					}
					return
				}
			}
			revision = acquisitionFormRevision(ctx, cfg.ID, form, cfg.revision)
			cfg.Key = ""
			sendJSON(w, 200, map[string]any{"config": acquisitionSettingsView{arrConfig: cfg, Kind: d.Kind, Label: d.Label, Form: &form, FormRevision: revision}, "options": opt})
		})
	}
	mux.HandleFunc("POST /api/v1/acquisition/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		if !guard(w, r) {
			return
		}
		ctx, done, d, err := c.sessionConnector(r.Context(), r.PathValue("id"), allowed)
		defer done()
		if errors.Is(err, errUndeclaredConnector) {
			problem(w, 404, err.Error())
			return
		}
		if err != nil {
			problem(w, 409, err.Error())
			return
		}
		if !c.requestMu.TryLock() {
			problem(w, 409, "Une opération est en cours.")
			return
		}
		defer c.requestMu.Unlock()
		if err := (a.ConfigurationStore{DB: c.db}).Pause(ctx, d.ID); err != nil {
			problem(w, 500, "Pause non enregistrée.")
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/v1/acquisition/requests", func(w http.ResponseWriter, r *http.Request) {
		if !guard(w, r) {
			return
		}
		items, err := c.requests(r.Context())
		if err != nil {
			problem(w, 500, "Demandes indisponibles.")
			return
		}
		filtered := []acquisitionRequest{}
		for _, v := range items {
			if allowed(v.Kind) {
				filtered = append(filtered, v)
			}
		}
		sendJSON(w, 200, filtered)
	})
	for _, route := range []string{"POST /api/v1/acquisition/preview", "POST /api/v1/acquisition/requests"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			if !guard(w, r) {
				return
			}
			var in requestInput
			if !readJSON(w, r, &in) {
				return
			}
			work, err := c.work(r.Context(), in.WorkID)
			if err != nil || !allowed(work.Kind) {
				problem(w, 404, "Œuvre inconnue.")
				return
			}
			// #25: requestMu is taken before the destination is read, so settings
			// changes (which take it too) cannot happen between the permission
			// check and its use. The destination is read once: the folder of the
			// connector the administrator enabled for this kind, within the
			// declaration of the active component; the same snapshot is checked,
			// previewed, confirmed and submitted. Component changes cancel the
			// session. Only an administrator learns why no connector serves this
			// kind; any other account gets the permission refusal.
			if !c.requestMu.TryLock() {
				problem(w, 409, "Une demande ou une vérification est en cours. Réessayez dans un instant.")
				return
			}
			defer c.requestMu.Unlock()
			ctx, done, err := (arrClient{arrConfig{owner: c}}).openSession(r.Context())
			defer done()
			var connector policy.ConnectorDeclaration
			var dest arrConfig
			if err == nil {
				connector, dest, err = c.activeConnector(ctx, work.Kind)
			}
			if err != nil {
				if u := viewer(ctx); u != nil && u.Admin {
					problem(w, 400, err.Error())
				} else {
					problem(w, 403, "Votre compte ne peut pas demander un téléchargement dans cette bibliothèque.")
				}
				return
			}
			if !canLibrary(ctx, dest.Library, work.Kind, "request") {
				problem(w, 403, "Votre compte ne peut pas demander un téléchargement dans cette bibliothèque.")
				return
			}
			all, err := c.requests(r.Context())
			if err != nil {
				problem(w, 500, "Demandes indisponibles.")
				return
			}
			for _, v := range all {
				if v.WorkID == in.WorkID && (v.Season == in.Season || v.Season == -1) {
					if r.URL.Path == "/api/v1/acquisition/requests" {
						sendJSON(w, 200, v)
					} else {
						problem(w, 409, "Cette demande existe déjà. Retrouvez son état dans Demandes.")
					}
					return
				}
			}
			if len(all) >= 1000 {
				problem(w, 409, "La limite de 1 000 demandes de ce prototype est atteinte.")
				return
			}
			p, cfg, obj, external, err := c.previewRequest(ctx, in, work, connector, dest)
			if err != nil {
				problem(w, 400, err.Error())
				return
			}
			if r.URL.Path == "/api/v1/acquisition/preview" {
				sendJSON(w, 200, p)
				return
			}
			if in.Confirmation == "" || in.Confirmation != p.Confirmation {
				problem(w, 409, "La destination a changé. Fermez puis rouvrez la demande pour la vérifier.")
				return
			}
			v := acquisitionRequest{Root: cfg.Root, ID: rand.Text(), WorkID: in.WorkID, Title: work.Metadata.Title, Kind: work.Kind, Connector: cfg.ID, Endpoint: cfg.URL, Library: cfg.Library, Season: in.Season, ExternalID: external, State: "uncertain", Message: "Envoi en cours ; confirmation du service attendue.", Uncertain: true, Created: time.Now().Unix()}
			if err = c.saveRequest(r.Context(), v); err != nil {
				problem(w, 500, "Demande non enregistrée. Aucun envoi effectué.")
				return
			}
			// Persist the intent before any remote write. A crash or ambiguous timeout
			// must never trigger an automatic replay of a search command.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 90*time.Second)
			defer cancel()
			v.RemoteID, err = (arrClient{cfg}).submit(ctx, obj, in.Season)
			if err != nil {
				v.Message = "Envoi non confirmé. " + err.Error() + " Vérifiez dans " + cfg.ID + " avant toute nouvelle recherche."
			} else {
				v.State = "waiting"
				v.Message = "Demande acceptée. Le service surveille les disponibilités."
				v.Uncertain = false
			}
			if err = c.saveRequest(ctx, v); err != nil {
				problem(w, 500, "Envoi effectué, suivi non enregistré. Consultez le service avant toute nouvelle recherche.")
				return
			}
			sendJSON(w, 201, v)
		})
	}
	mux.HandleFunc("POST /api/v1/acquisition/sync", func(w http.ResponseWriter, r *http.Request) {
		if !guard(w, r) {
			return
		}
		if !c.requestMu.TryLock() {
			problem(w, 409, "Une vérification est déjà en cours.")
			return
		}
		defer c.requestMu.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		c.syncRequests(ctx, allowed, true)
		sendJSON(w, 200, map[string]bool{"ok": true})
	})
}

func (c *catalog) acquisitionWorker(ctx context.Context, allowed func(string) bool) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		if c.requestMu.TryLock() {
			run, cancel := context.WithTimeout(ctx, 50*time.Second)
			c.syncRequests(run, allowed, false)
			cancel()
			c.requestMu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
func (c *catalog) syncRequests(ctx context.Context, allowed func(string) bool, force bool) {
	all, err := c.requests(ctx)
	if err != nil {
		return
	}
	// Old requests rotate with new ones. A per-cycle deadline bounds remote work.
	// One session per cycle, opened for the first request due: its component
	// declares the connectors that may still be followed.
	//
	// #26: without an active declaration (component disabled, absent or
	// refused), due requests are paused before any connector setting is read
	// or any service is called; they are kept, and the next cycle with an
	// active component resumes tracking (tracking never submits again). An
	// interrupted cycle (cancellation, deadline) changes nothing, whereas a
	// component disabled during the cycle pauses the request being tracked.
	cycle := ctx
	pause := func(v acquisitionRequest, message string) {
		v.State, v.Message = "paused", message
		_ = c.saveRequest(cycle, v)
	}
	const componentPaused = "Suivi en pause : le composant de demandes est désactivé, absent ou refusé. Il reprendra à sa réactivation ; les téléchargements déjà envoyés continuent dans le service."
	var session *acquisitionSession
	var unavailable error
	for i := len(all) - 1; i >= 0; i-- {
		v := all[i]
		if cycle.Err() != nil {
			return
		}
		if !allowed(v.Kind) {
			continue
		}
		interval := 45 * time.Second
		if v.State == "available" {
			interval = 15 * time.Minute
		}
		if !force && time.Since(time.Unix(v.Updated, 0)) < interval {
			continue
		}
		if session == nil && unavailable == nil {
			sessionCtx, done, err := (arrClient{arrConfig{owner: c}}).openSession(cycle)
			if err != nil {
				if cycle.Err() != nil {
					return
				}
				unavailable = err
			} else {
				defer done()
				ctx = sessionCtx
				session = ctx.Value(acquisitionSessionKey{}).(*acquisitionSession)
			}
		}
		if unavailable != nil || errors.Is(context.Cause(ctx), errRecognitionUnavailable) {
			pause(v, componentPaused)
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if d, ok := session.declared(v.Connector); !ok || d.Kind != v.Kind {
			pause(v, "Suivi en pause : ce connecteur n’est plus déclaré par le composant de demandes actif. Les téléchargements déjà envoyés continuent dans le service.")
			continue
		}
		original := v
		cfg, err := c.arrConfig(ctx, v.Connector)
		if err != nil {
			continue
		}
		if !cfg.Enabled || cfg.URL != v.Endpoint {
			v.State = "paused"
			v.Message = "Suivi en pause : connecteur désactivé ou adresse modifiée. Les téléchargements déjà envoyés continuent dans le service."
			_ = c.saveRequest(ctx, v)
			continue
		}
		err = c.syncRequest(ctx, cfg, &v, allowed)
		if err != nil && ctx.Err() != nil {
			// Interrupted while tracking: a disabled component pauses the
			// request as it was; a cancelled cycle leaves it unchanged.
			if errors.Is(context.Cause(ctx), errRecognitionUnavailable) {
				pause(original, componentPaused)
			}
			continue
		}
		if err != nil {
			v.Message = err.Error()
			if v.Uncertain {
				v.State = "uncertain"
			} else {
				v.State = "unreachable"
			}
		}
		_ = c.saveRequest(ctx, v)
	}
}
func (c *catalog) syncRequest(ctx context.Context, cfg arrConfig, v *acquisitionRequest, allowed func(string) bool) error {
	cfg.owner = c
	a := arrClient{cfg}
	ctx, done, err := a.openSession(ctx)
	if err != nil {
		return err
	}
	defer done()
	reader, err := a.trackingReader(ctx)
	if err != nil {
		return err
	}
	defer reader.engine.Close()
	obj, err := a.find(ctx, v.ExternalID)
	if err != nil {
		return err
	}
	observations, episodes, err := a.trackingObservations(ctx, reader, *v, obj)
	if err != nil {
		return err
	}
	if err = applyAcquisitionTracking(ctx, reader, observations, v); err != nil {
		return err
	}
	if v.Imported > 0 {
		c.metadataMu.Lock()
		defer c.metadataMu.Unlock()
		// One scan per destination every five minutes, regardless of request count.
		if c.requestScans == nil {
			c.requestScans = map[string]time.Time{}
		}
		target := cfg
		target.Library = v.Library
		if time.Since(c.requestScans[v.Library]) >= 5*time.Minute {
			l, e := c.requestLibrary(ctx, target, v.Kind)
			if e == nil {
				_, e = c.scan(ctx, l, false)
				if e == nil {
					c.requestScans[v.Library] = time.Now()
				}
			}
		}
		// Identity comes from a confirmed import and its exact mapped path.
		// Failed path mapping leaves ordinary conservative identification in charge.
		if err := c.prioritizeImport(ctx, a, *v, obj, episodes); err != nil {
			return err
		}
		v.Local, err = c.acquisitionAvailability(ctx, reader, *v, observations)
		if err != nil {
			return err
		}
		observations.Local = v.Local
		return applyAcquisitionTracking(ctx, reader, observations, v)
	}
	return nil
}
