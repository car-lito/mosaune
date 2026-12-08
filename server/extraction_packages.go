package main

import (
	"context"
	"database/sql"
	"errors"
	a "mosaune/extensionkit/capabilities/acquisition/v1"
	tags "mosaune/extensionkit/capabilities/audiotags/v1"
	"mosaune/extensionkit/packageformat"
	"strings"
)

// Fold the existing audio-tag package into the shared executable lifecycle.
// No registry intent is changed, including disabled or already removed packages.
func migrateExtractionPackages(db *sql.DB) error {
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v >= 21 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if pending, e := pendingMediaBootstrap(context.Background(), tx); e != nil {
		return e
	} else if pending {
		if _, e = tx.Exec("DROP TABLE local_metadata_packages; PRAGMA user_version=21"); e != nil {
			return e
		}
		return tx.Commit()
	}
	if _, err = tx.Exec(`INSERT INTO recognition_packages(id,kind,code) SELECT id,'audiotags',code FROM local_metadata_packages;
 INSERT INTO recognition_selection(kind,id) VALUES('audiotags','mosaune.music.tags') ON CONFLICT(kind) DO NOTHING;
 DROP TABLE local_metadata_packages;
 PRAGMA user_version=21;`); err != nil {
		return err
	}
	return tx.Commit()
}

// Returns the host slot, not an arbitrary module-provided database/table name.
func audioTagsImport(p packageformat.Executable) (string, error) {
	m := p.Manifest
	d := m.Module
	if len(m.Contributions) != 1 || m.Contributions[0].Role != tags.Capability || m.Contributions[0].Target != "music" || len(d.Capabilities) != 1 || d.Capabilities[0] != tags.Capability || len(d.Dependencies) != 0 || len(d.Services) != 1 || d.Services[0].Name != tags.Service || len(d.Services[0].Operations) != 1 || d.Services[0].Operations[0] != "range" {
		return "", errors.New("Lecteur musical incompatible : seul l’accès limité au fichier en cours est accepté, sans réseau ni dépendance.")
	}
	return "audiotags", nil
}

// validateExtractionCode checks an unsigned component (see validateComponentCode).
func validateExtractionCode(ctx context.Context, p packageformat.Executable) error {
	return validateComponentCode(ctx, p, false)
}

// validateComponentCode runs the component's declarations before install.
// trusted: the archive is signed by a trusted key, so a request component may
// declare connectors beyond the historical list.
func validateComponentCode(ctx context.Context, p packageformat.Executable, trusted bool) error {
	kind, err := validateRecognitionImport(p)
	if err != nil {
		return err
	}
	if kind == "acquisition" {
		reader, err := loadFactProjector(ctx, p.Manifest.Module, p.Code, "acquisition.plan.v1")
		var declared []a.ConnectorDeclaration
		if err == nil {
			declared, err = readAcquisitionConnectors(ctx, reader, p.Manifest.MinCore, trusted)
			if err != nil {
				reader.engine.Close()
			}
		}
		if err == nil {
			if packageformat.Compare(p.Manifest.MinCore, "0.0.60") >= 0 {
				var info struct {
					Version int `json:"version"`
				}
				err = reader.call(ctx, "tracking-info", struct{}{}, &info)
				if err == nil && info.Version != 1 {
					err = errors.New("Version de suivi incompatible.")
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.61") >= 0 {
				for _, connector := range declared {
					if _, err = readAcquisitionTransport(ctx, reader, connectorQuery(connector)); err != nil {
						break
					}
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.62") >= 0 {
				for _, connector := range declared {
					if _, err = readAcquisitionSettings(ctx, reader, connectorQuery(connector)); err != nil {
						break
					}
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.63") >= 0 {
				for _, connector := range declared {
					if _, err = readAcquisitionWire(ctx, reader, connectorQuery(connector)); err != nil {
						break
					}
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.64") >= 0 {
				var info struct{ Version int }
				err = reader.call(ctx, "workflow-info", struct{}{}, &info)
				if err == nil && info.Version != 1 {
					err = errors.New("Version du programme d’envoi incompatible.")
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.65") >= 0 {
				for _, connector := range declared {
					q := connectorQuery(connector)
					for _, id := range []int{0, 1} {
						if _, err = readAcquisitionObservations(ctx, reader, a.ObservationQuery{Connector: q.Connector, Model: q.Model, RemoteID: id}); err != nil {
							break
						}
					}
					if err != nil {
						break
					}
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.67") >= 0 {
				for _, query := range []a.PreviewQuery{{Kind: "films", Season: -1}, {Kind: "series", Season: -1}, {Kind: "series", Season: 1}} {
					if _, err = readAcquisitionPreview(ctx, reader, query); err != nil {
						break
					}
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.68") >= 0 {
				for _, query := range []a.PreviewQuery{{Kind: "films", Season: -1}, {Kind: "series", Season: 1}} {
					var plan a.ImportPlan
					if plan, err = readAcquisitionImports(ctx, reader, query); err != nil {
						break
					}
					q := a.ImportQuery{Scope: query, Candidates: []a.ImportCandidate{}}
					var out a.ImportResult
					if err = reader.call(ctx, "match-imports", q, &out); err != nil {
						break
					}
					if err = out.Validate(q, plan); err != nil {
						break
					}
				}
			}
			if err == nil && packageformat.Compare(p.Manifest.MinCore, "0.0.69") >= 0 {
				for _, kind := range []string{"films", "series"} {
					if _, err = readAcquisitionAvailability(ctx, reader, a.AvailabilityQuery{Scope: a.PreviewQuery{Kind: kind, Season: -1}}); err != nil {
						break
					}
				}
			}
			reader.engine.Close()
		}
		return err
	}
	if kind == "music-results" {
		r, e := loadFactProjector(ctx, p.Manifest.Module, p.Code, "metadata.music-results.v1")
		if e == nil {
			e = checkMusicRequests(ctx, r)
			if e == nil {
				e = checkMusicVisuals(ctx, r)
			}
			r.engine.Close()
		}
		return e
	}
	if kind == "detail-experience" {
		r, e := loadFactProjector(ctx, p.Manifest.Module, p.Code, "media.detail-experience.v1")
		if e == nil {
			r.engine.Close()
		}
		return e
	}
	if kind == "detail-header" {
		r, e := loadFactProjector(ctx, p.Manifest.Module, p.Code, "media.detail-header.v1")
		if e == nil {
			r.engine.Close()
		}
		return e
	}
	if kind == "detail-information" {
		r, e := loadFactProjector(ctx, p.Manifest.Module, p.Code, "media.detail-sections.v1")
		if e != nil {
			return e
		}
		r.engine.Close()
		return nil
	}
	if kind == "detail-series" {
		r, e := loadFactProjector(ctx, p.Manifest.Module, p.Code, "media.detail-list.v1")
		if e != nil {
			return e
		}
		r.engine.Close()
		return nil
	}
	if strings.HasPrefix(kind, "catalogue-") {
		r, e := loadCataloguer(ctx, p.Manifest.Module, p.Code)
		if e != nil {
			return e
		}
		r.engine.Close()
		return nil
	}
	if kind == "audiotags" {
		r, e := loadAudioTags(ctx, p.Manifest.Module, p.Code)
		if e != nil {
			return e
		}
		r.engine.Close()
		return nil
	}
	r, err := loadMediaRecognizer(ctx, p.Manifest.Module, p.Code)
	if err != nil {
		return err
	}
	r.close()
	return nil
}
