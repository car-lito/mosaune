package main

import (
	"context"
	"encoding/json"
	"errors"
	recognitionv2 "mosaune/extensionkit/capabilities/recognition/v2"
	"time"
)

// Neutral primitives applying the work decisions declared by a family's
// recognition module (media.recognition.v2). The server names no media kind
// here: which files are parts of a work, which title is searched and who may
// identify a file are the module's choices. A record without a decision
// (version 1 module, or not re-recognized yet) is never given one by default.
type workDecision struct {
	Title          string `json:"title,omitempty"`
	Part           bool   `json:"part,omitempty"`
	Identification string `json:"identification"`
}

func decisionOf(item recognitionv2.Item) *workDecision {
	if item.Work == nil || item.Identification == "" {
		return nil
	}
	return &workDecision{Title: item.Work.Title, Part: item.Work.Part, Identification: item.Identification}
}

var (
	errRecognitionUndeclared = errors.New("Ce fichier attend une nouvelle analyse : son module de reconnaissance n’a pas encore indiqué l’œuvre à identifier. Relancez l’analyse de la bibliothèque avec un module à jour.")
	errRecognitionLocal      = errors.New("Ce fichier garde sa fiche locale : son module de reconnaissance l’exclut de l’identification (par exemple plusieurs épisodes dans un même fichier).")
)

// identifiable says whether a file may be linked to a work at all, by an
// explicit choice or automatically.
func identifiable(m Metadata) error {
	switch {
	case m.Recognition == nil:
		return errRecognitionUndeclared
	case m.Recognition.Identification == recognitionv2.Local:
		return errRecognitionLocal
	}
	return nil
}

// automaticTitle returns the title the queue may search, or "" when the
// module reserves the file for a manual choice.
func automaticTitle(m Metadata) string {
	if m.Recognition == nil || m.Recognition.Identification != recognitionv2.Automatic {
		return ""
	}
	return m.Recognition.Title
}

// workRecord turns a file's identified record into the record of its work.
// For a part, the work takes the provider's container title (the shared
// `series` field; otherwise the module's work title) and never the part's own
// synopsis, people or genres.
func workRecord(m Metadata) Metadata {
	if m.Recognition != nil && m.Recognition.Part {
		if m.Series != "" {
			m.Title = m.Series
		} else {
			m.Title = m.Recognition.Title
		}
		m.Overview = ""
		m.Cast = nil
		m.Genres = nil
	}
	m.Recognition = nil
	return m
}

// completeRecognitionDecisions re-recognizes, by name only (no file or
// network access), the stored records that have no decision yet, with the
// module currently selected for each active kind. It writes the decision key
// only: identifications, manual choices and progress are untouched. A version
// 1 module, a disabled module or a stale session writes nothing.
func (c *catalog) completeRecognitionDecisions(ctx context.Context, allowed func(string) bool) {
	for _, m := range availableModules {
		for _, kind := range m.Kinds {
			if allowed(kind) {
				_ = c.completeKindDecisions(ctx, kind)
			}
		}
	}
}

// Test hook: runs after recognition, before the write.
var recognitionDecisionsHook func()

func (c *catalog) completeKindDecisions(ctx context.Context, kind string) error {
	type pending struct{ id, path, revision string }
	rows, err := c.db.QueryContext(ctx, `SELECT m.id,m.relative_path,m.revision FROM media m JOIN libraries l ON l.id=m.library_id JOIN metadata d ON d.media_id=m.id AND d.revision=m.revision WHERE l.kind=? AND m.available=1 AND json_type(d.data,'$.recognition') IS NULL ORDER BY m.id`, kind)
	if err != nil {
		return err
	}
	list := []pending{}
	for rows.Next() {
		var p pending
		if err = rows.Scan(&p.id, &p.path, &p.revision); err != nil {
			rows.Close()
			return err
		}
		list = append(list, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(list) == 0 {
		return err
	}
	call, reader, finish, err := c.openRecognizer(ctx, kind)
	if err != nil {
		return err
	}
	defer finish()
	decisions := make([]*workDecision, len(list))
	for start := 0; start < len(list); start += recognitionv2.BatchSize {
		end := min(start+recognitionv2.BatchSize, len(list))
		names := make([]string, end-start)
		for i := range names {
			names[i] = list[start+i].path
		}
		items, e := reader.recognize(call, names)
		if e != nil {
			return e
		}
		for i, item := range items {
			decisions[start+i] = decisionOf(item)
		}
	}
	if recognitionDecisionsHook != nil {
		recognitionDecisionsHook()
	}
	// A module disabled, removed or replaced since the recognition cancels
	// the session: nothing from it is written.
	unlock, err := c.recognitionCommit(call)
	if err != nil {
		return err
	}
	defer unlock()
	tx, err := c.db.BeginTx(call, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, p := range list {
		if decisions[i] == nil {
			continue
		}
		raw, _ := json.Marshal(decisions[i])
		// Same file revision and still undecided: a scan or a newer module
		// choice in between wins.
		if _, err = tx.ExecContext(call, `UPDATE metadata SET data=json_set(data,'$.recognition',json(?)) WHERE media_id=? AND revision=? AND json_type(data,'$.recognition') IS NULL`, string(raw), p.id, p.revision); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// touchWork keeps an existing work listed without rewriting its record.
func (c *catalog) touchWork(ctx context.Context, id string) error {
	_, err := c.db.ExecContext(ctx, `UPDATE works SET touched=? WHERE id=?`, time.Now().UnixNano(), id)
	return err
}
