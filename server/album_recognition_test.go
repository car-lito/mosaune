package main

import (
	"errors"
	"testing"
)

// An album association is a manual identification: through the real route, a
// file whose module declared "local", or declared nothing, is refused and
// nothing is linked (owner review of 0.0.101).
func TestAlbumAssociationHonorsRecognition(t *testing.T) {
	for _, decision := range []string{`{"identification":"local"}`, `null`} {
		t.Run(decision, func(t *testing.T) {
			c, _, _, items, work := albumAssociationFixture(t)
			var err error
			if decision == `null` {
				_, err = c.db.Exec(`UPDATE metadata SET data=json_remove(data,'$.recognition')`)
			} else {
				_, err = c.db.Exec(`UPDATE metadata SET data=json_set(data,'$.recognition',json(?))`, decision)
			}
			if err != nil {
				t.Fatal(err)
			}
			h, token := handlerFor(t, c, "video,music")
			r := call(t, h, "POST", "/api/v1/music/associate", token, map[string]string{"mediaId": items[0].ID, "workId": work})
			if r.Code != 409 || len(albumLinks(t, c)) != 0 {
				t.Fatalf("association accepted: status=%d links=%v %s", r.Code, albumLinks(t, c), r.Body.String())
			}
		})
	}
}

// One refused member of the group refuses the whole operation: no partial
// album. A decision changed between the read and the write (another module,
// a new analysis) refuses it too, even when the file was allowed when read.
func TestAlbumAssociationRecognitionWholeAndCurrent(t *testing.T) {
	c, ctx, _, items, work := albumAssociationFixture(t)
	if _, err := c.db.Exec(`UPDATE metadata SET data=json_set(data,'$.recognition',json('{"identification":"local"}')) WHERE media_id=?`, items[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := associate(t, c, ctx, items[0].ID, work); !errors.Is(err, errRecognitionLocal) || len(albumLinks(t, c)) != 0 {
		t.Fatal("group member not checked", err, albumLinks(t, c))
	}
	if _, err := c.db.Exec(`UPDATE metadata SET data=json_set(data,'$.recognition',json('{"title":"Second","identification":"automatic"}')) WHERE media_id=?`, items[1].ID); err != nil {
		t.Fatal(err)
	}
	listed, err := c.items(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Read while allowed, then the stored decision becomes "manual" (still
	// identifiable, but no longer the decision that was read).
	if _, err = c.db.Exec(`UPDATE metadata SET data=json_set(data,'$.recognition',json('{"identification":"manual"}')) WHERE media_id=?`, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = c.associateAlbumGroup(ctx, listed, items[0].ID, work); !errors.Is(err, errAlbumFilesChanged) || len(albumLinks(t, c)) != 0 {
		t.Fatal("stale decision accepted", err, albumLinks(t, c))
	}
	// With current, allowed decisions the association still works.
	if n, err := associate(t, c, ctx, items[0].ID, work); err != nil || n != 2 {
		t.Fatal("allowed association refused", n, err)
	}
}
