package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	catalogue "mosaune/extensionkit/capabilities/catalogue/v1"
)

var (
	errAlbumGroupUnavailable = errors.New("Association impossible : aucun module de catalogue musical n’est actif et choisi, ou il a changé pendant l’opération. Rien n’a été enregistré. Activez et choisissez un catalogue musical dans Extensions, puis réessayez.")
	errAlbumFilesChanged     = errors.New("Des fichiers ont changé pendant l’association. Rien n’a été enregistré. Rechargez la bibliothèque, puis réessayez.")
	errAlbumRightsChanged    = errors.New("Vos droits sur ces bibliothèques ont changé pendant l’association. Rien n’a été enregistré.")
)

// associateAlbumGroup links a local music file, and the files the selected
// music catalogue component groups with it, to a detailed edition.
//   - Groups come only from the selected catalogue-music component: there is no
//     host rule (album/artist name) and no fallback when it is absent.
//   - An empty group key means "individual file": only the chosen file is
//     linked, never every ungrouped file.
//   - Grouping and writing share one component session: a disable, update or
//     other selection during the projection cancels the write (projectCatalogueKind).
//   - In the write transaction, the account's rights are read again from the
//     database (not from the request's session snapshot) and the grouping
//     inputs (visible files, names, metadata, revisions) must be unchanged;
//     any difference aborts the whole association.
//
// items must be the caller's catalogue view (c.items); groups are computed on
// the files the account can view, as the catalogue shows them, and only files
// it can edit are linked. Returns the number of linked files.
func (c *catalog) associateAlbumGroup(ctx context.Context, items []media, mediaID, workID string) (int, error) {
	const kind = "music"
	indices := []int{}
	target := -1
	used := map[string]catalogue.Facts{}
	for i := range items {
		if items[i].Kind != kind || !canLibrary(ctx, items[i].LibraryID, items[i].Kind, "view") {
			continue
		}
		if items[i].ID == mediaID {
			target = i
		}
		indices = append(indices, i)
		used[items[i].ID] = catalogueFacts(items[i])
	}
	if target < 0 {
		return 0, errAlbumFilesChanged
	}
	linked := 0
	c.catalogueMu.Lock()
	defer c.catalogueMu.Unlock()
	err := c.projectCatalogueKind(ctx, kind, items, indices, func() error {
		group := items[target].Catalogue
		if group == nil {
			return errAlbumGroupUnavailable
		}
		tx, err := c.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		current, err := currentRights(ctx, tx)
		if err != nil {
			return err
		}
		if err := sameGroupingInputs(ctx, current, tx, kind, items, used); err != nil {
			return err
		}
		for _, i := range indices {
			item := items[i]
			same := i == target || (group.Key != "" && item.Catalogue != nil && item.Catalogue.Key == group.Key)
			if !same {
				continue
			}
			edit := canLibrary(current, item.LibraryID, item.Kind, "edit")
			if edit != canLibrary(ctx, item.LibraryID, item.Kind, "edit") {
				return errAlbumRightsChanged
			}
			if !edit {
				continue
			}
			// An album association is a manual identification: each linked
			// file's recognition module must allow it, and the decision read
			// must still be the stored one (no exception for albums).
			if err := sameIdentifiableDecision(ctx, tx, item); err != nil {
				return err
			}
			// The file must still be the one that was grouped.
			result, err := tx.ExecContext(ctx, `INSERT INTO album_links(media_id,work_id,revision) SELECT id,?,revision FROM media WHERE id=? AND revision=? ON CONFLICT(media_id) DO UPDATE SET work_id=excluded.work_id,revision=excluded.revision`, workID, item.ID, item.Revision)
			if err != nil {
				return err
			}
			if n, _ := result.RowsAffected(); n != 1 {
				return errAlbumFilesChanged
			}
			linked++
		}
		return tx.Commit()
	})
	// No component selected/enabled (beginRecognition), or it was disabled,
	// updated or replaced while grouping (recognitionCommit cancellation cause).
	if errors.Is(err, errRecognitionUnavailable) {
		return 0, errAlbumGroupUnavailable
	}
	if err != nil {
		return 0, err
	}
	return linked, nil
}

// sameIdentifiableDecision refuses a file whose module declared "local" or
// nothing (errRecognitionLocal / errRecognitionUndeclared), then checks inside
// the write transaction that its stored decision is the one that was read.
func sameIdentifiableDecision(ctx context.Context, tx *sql.Tx, item media) error {
	md := Metadata{}
	if item.Metadata != nil {
		md = *item.Metadata
	}
	if err := identifiable(md); err != nil {
		return fmt.Errorf("Association impossible, rien n’a été enregistré. %w", err)
	}
	read, _ := json.Marshal(md.Recognition) // not nil: identifiable refused it
	var stored string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(json_extract(d.data,'$.recognition'),'') FROM metadata d JOIN media m ON m.id=d.media_id AND d.revision=m.revision WHERE m.id=?`, item.ID).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if stored != string(read) {
		return errAlbumFilesChanged
	}
	return nil
}

// currentRights returns ctx with the viewer's account as stored now. The
// request's identity is a snapshot taken when the session was read; an
// administrator may have changed grants, disabled the account or revoked the
// session since. Read inside the write transaction: the catalogue database
// has a single connection, so these checks and the write are not separated
// by another write. Without a viewer (internal call), ctx is returned unchanged.
func currentRights(ctx context.Context, tx *sql.Tx) (context.Context, error) {
	u := viewer(ctx)
	if u == nil {
		return ctx, nil
	}
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT data FROM accounts WHERE id=?`, u.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errAlbumRightsChanged
	}
	if err != nil {
		return nil, err
	}
	var a account
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return nil, err
	}
	if a.Disabled || a.ID != u.ID {
		return nil, errAlbumRightsChanged
	}
	// A session revoked (sign-out, password reset, account edit) before the
	// write stops it, even though the request was authenticated earlier.
	if u.Session != "" {
		var live bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE id=? AND user_id=? AND expires>unixepoch())`, u.Session, u.ID).Scan(&live); err != nil {
			return nil, err
		}
		if !live {
			return nil, errAlbumRightsChanged
		}
	}
	fresh := *u
	fresh.account = a
	return context.WithValue(ctx, identityKey{}, &fresh), nil
}

// sameGroupingInputs checks, inside the write transaction, that the files the
// account can view now are exactly those that were grouped, with the same
// revision and the same facts given to the catalogue component. A metadata
// edit does not change a file's revision, so the facts are compared too.
func sameGroupingInputs(before, current context.Context, tx *sql.Tx, kind string, items []media, used map[string]catalogue.Facts) error {
	revisions := map[string]string{}
	for _, m := range items {
		if _, ok := used[m.ID]; ok {
			revisions[m.ID] = m.Revision
		}
	}
	rows, err := tx.QueryContext(before, `SELECT m.id,m.library_id,m.name,m.relative_path,m.revision,COALESCE(d.data,'{}') FROM media m JOIN libraries l ON l.id=m.library_id LEFT JOIN metadata d ON d.media_id=m.id AND d.revision=m.revision WHERE m.available=1 AND l.kind=?`, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := 0
	changed, rights := false, false
	for rows.Next() {
		m := media{Kind: kind}
		var data string
		if err := rows.Scan(&m.ID, &m.LibraryID, &m.Name, &m.Filename, &m.Revision, &data); err != nil {
			return err
		}
		now := canLibrary(current, m.LibraryID, kind, "view")
		if now != canLibrary(before, m.LibraryID, kind, "view") {
			rights = true
			continue
		}
		if !now {
			continue
		}
		facts, ok := used[m.ID]
		if !ok {
			changed = true // a file appeared and could join the group
			continue
		}
		seen++
		_ = json.Unmarshal([]byte(data), &m.Metadata)
		applyMetadataName(&m)
		if m.Revision != revisions[m.ID] || catalogueFacts(m) != facts {
			changed = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	switch {
	case rights:
		return errAlbumRightsChanged
	case changed || seen != len(used):
		return errAlbumFilesChanged
	}
	return nil
}
