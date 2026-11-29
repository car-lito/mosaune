package main

import (
	"context"
	"errors"
)

var (
	errAlbumGroupUnavailable = errors.New("Association impossible : aucun module de catalogue musical n’est actif et choisi, ou il a changé pendant l’opération. Rien n’a été enregistré. Activez et choisissez un catalogue musical dans Extensions, puis réessayez.")
	errAlbumFilesChanged     = errors.New("Des fichiers ont changé pendant l’association. Rien n’a été enregistré. Rechargez la bibliothèque, puis réessayez.")
)

// associateAlbumGroup links a local music file, and the files the selected
// music catalogue component groups with it, to a detailed edition.
//   - Groups come only from the selected catalogue-music component: there is no
//     host rule (album/artist name) and no fallback when it is absent.
//   - An empty group key means "individual file": only the chosen file is
//     linked, never every ungrouped file.
//   - Grouping and writing share one component session: a disable, update or
//     other selection during the projection cancels the write (projectCatalogueKind).
//   - Rights and file revisions are checked again in the write transaction.
//
// items must be the caller's catalogue view (c.items); groups are computed on
// the files the account can view, as the catalogue shows them, and only files
// it can edit are linked. Returns the number of linked files.
func (c *catalog) associateAlbumGroup(ctx context.Context, items []media, mediaID, workID string) (int, error) {
	indices := []int{}
	target := -1
	for i := range items {
		if items[i].Kind != "music" || !canLibrary(ctx, items[i].LibraryID, items[i].Kind, "view") {
			continue
		}
		if items[i].ID == mediaID {
			target = i
		}
		indices = append(indices, i)
	}
	if target < 0 {
		return 0, errAlbumFilesChanged
	}
	linked := 0
	c.catalogueMu.Lock()
	defer c.catalogueMu.Unlock()
	err := c.projectCatalogueKind(ctx, "music", items, indices, func() error {
		group := items[target].Catalogue
		if group == nil {
			return errAlbumGroupUnavailable
		}
		tx, err := c.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, i := range indices {
			item := items[i]
			same := i == target || (group.Key != "" && item.Catalogue != nil && item.Catalogue.Key == group.Key)
			if !same || !canLibrary(ctx, item.LibraryID, item.Kind, "edit") {
				continue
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
