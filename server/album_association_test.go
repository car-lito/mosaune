package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// Two files of the same album, a detailed edition and the linked work per file.
func albumAssociationFixture(t *testing.T) (*catalog, context.Context, library, []media, string) {
	t.Helper()
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	dir := t.TempDir()
	putFile(t, dir, "first.flac", "first")
	putFile(t, dir, "second.flac", "second")
	l, err := c.scan(ctx, library{Kind: "music", Path: dir}, true)
	if err != nil {
		t.Fatal(err)
	}
	for i, item := range getItems(t, c) {
		if err = c.saveMetadata(ctx, item, Metadata{Title: []string{"Premier", "Second"}[i], Album: "Album", AlbumArtist: "Artiste", Track: i + 1, Disc: 1, Provider: "tags"}); err != nil {
			t.Fatal(err)
		}
	}
	work, err := c.rememberWork(ctx, "music", Metadata{Title: "Album", Album: "Album", Artist: "Artiste", Provider: "musicbrainz", ProviderID: "edition", Tracks: []CatalogTrack{{Title: "Premier", Number: 1, Disc: 1}, {Title: "Second", Number: 2, Disc: 1}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	return c, ctx, l, getItems(t, c), work
}

func albumLinks(t *testing.T, c *catalog) map[string]string {
	t.Helper()
	rows, err := c.db.Query(`SELECT media_id,work_id FROM album_links`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	links := map[string]string{}
	for rows.Next() {
		var m, w string
		if err = rows.Scan(&m, &w); err != nil {
			t.Fatal(err)
		}
		links[m] = w
	}
	return links
}

// storeAccount writes a synthetic account as the accounts API stores it.
func storeAccount(t *testing.T, c *catalog, a account) {
	t.Helper()
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(`INSERT INTO accounts(id,name,password,data) VALUES(?,?,'unused-test-hash',?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`, a.ID, a.Name, string(data)); err != nil {
		t.Fatal(err)
	}
}

func associate(t *testing.T, c *catalog, ctx context.Context, mediaID, work string) (int, error) {
	t.Helper()
	items, err := c.items(testContext(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	return c.associateAlbumGroup(ctx, items, mediaID, work)
}

// The selected catalogue component decides the group: the factory one groups
// the album, a replacement returning empty keys links only the chosen file.
func TestAlbumAssociationFollowsSelectedCatalogue(t *testing.T) {
	c, ctx, _, items, work := albumAssociationFixture(t)
	if n, err := associate(t, c, ctx, items[0].ID, work); err != nil || n != 2 {
		t.Fatal("factory grouping", n, err)
	}
	if _, err := c.db.Exec(`DELETE FROM album_links`); err != nil {
		t.Fatal(err)
	}
	raw, pack := catalogueExample(t, "1.0.0")
	id := pack.Manifest.Module.ID
	installRecognitionExample(t, c, raw, pack)
	recognitionChange(t, c, id, "enable")
	recognitionChange(t, c, id, "select")
	// Empty group key = individual file, never "every ungrouped file".
	if n, err := associate(t, c, ctx, items[0].ID, work); err != nil || n != 1 {
		t.Fatal("replacement grouping", n, err)
	}
	if links := albumLinks(t, c); len(links) != 1 || links[items[0].ID] != work {
		t.Fatal("empty key grouped other files", links)
	}
	// Without an enabled selected component: refused, no host rule as fallback.
	recognitionChange(t, c, id, "disable")
	if _, err := associate(t, c, ctx, items[1].ID, work); !errors.Is(err, errAlbumGroupUnavailable) {
		t.Fatal("association without catalogue component", err)
	}
	if links := albumLinks(t, c); len(links) != 1 {
		t.Fatal("refused association wrote links", links)
	}
}

// A disable landing between grouping and writing cancels the write entirely,
// on a fresh projection and on a cached one.
func TestAlbumAssociationCancelledByChangeBeforeWrite(t *testing.T) {
	c, ctx, _, items, work := albumAssociationFixture(t)
	t.Cleanup(func() { catalogueProjectedHook = nil })
	for _, cached := range []bool{false, true} {
		if cached {
			// Warm the cache with the factory component, then select it again.
			recognitionChange(t, c, "catalogue-music", "enable")
			recognitionChange(t, c, "catalogue-music", "select")
			listed, err := c.items(testContext(context.Background()))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = associate(t, c, ctx, items[0].ID, work); err != nil {
				t.Fatal(err)
			}
			if _, ok := c.catalogueCache["music"]; !ok || len(listed) == 0 {
				t.Fatal("cache not warmed")
			}
			if _, err = c.db.Exec(`DELETE FROM album_links`); err != nil {
				t.Fatal(err)
			}
		}
		catalogueProjectedHook = func(kind string) {
			if kind == "music" {
				catalogueProjectedHook = nil
				recognitionChange(t, c, "catalogue-music", "disable")
			}
		}
		if _, err := associate(t, c, ctx, items[0].ID, work); !errors.Is(err, errAlbumGroupUnavailable) {
			t.Fatal("late grouping accepted", cached, err)
		}
		if links := albumLinks(t, c); len(links) != 0 {
			t.Fatal("cancelled association wrote links", cached, links)
		}
	}
}

// Only files the account may edit are linked, and a file changed since it was
// grouped aborts the whole association.
func TestAlbumAssociationChecksRightsAndRevisions(t *testing.T) {
	c, _, l, items, work := albumAssociationFixture(t)
	other := t.TempDir()
	putFile(t, other, "third.flac", "third")
	admin := testContext(context.Background())
	l2, err := c.scan(admin, library{Kind: "music", Path: other}, true)
	if err != nil {
		t.Fatal(err)
	}
	var third media
	for _, item := range getItems(t, c) {
		if item.LibraryID == l2.ID {
			third = item
		}
	}
	if err = c.saveMetadata(admin, third, Metadata{Title: "Troisième", Album: "Album", AlbumArtist: "Artiste", Track: 3, Disc: 1, Provider: "tags"}); err != nil {
		t.Fatal(err)
	}
	listener := account{ID: "listener", Name: "Listener", Kinds: []string{"music"}, Libraries: map[string]libraryGrant{l.ID: {View: true, Edit: true}, l2.ID: {View: true}}}
	storeAccount(t, c, listener)
	user := context.WithValue(context.Background(), identityKey{}, &identity{account: listener})
	if n, err := associate(t, c, user, items[0].ID, work); err != nil || n != 2 {
		t.Fatal("edit rights", n, err)
	}
	if links := albumLinks(t, c); links[third.ID] != "" || len(links) != 2 {
		t.Fatal("file without edit right linked", links)
	}
	if _, err = c.db.Exec(`DELETE FROM album_links`); err != nil {
		t.Fatal(err)
	}
	// A revision changed after the catalogue view was read: nothing is written.
	listed, err := c.items(admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.db.Exec(`UPDATE media SET revision='changed' WHERE id=?`, items[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = c.associateAlbumGroup(admin, listed, items[0].ID, work); !errors.Is(err, errAlbumFilesChanged) {
		t.Fatal("stale revision accepted", err)
	}
	if links := albumLinks(t, c); len(links) != 0 {
		t.Fatal("partial association written", links)
	}
}

// A metadata edit does not change the file revision: the facts given to the
// catalogue component are compared before writing, and a stale group aborts
// the whole association (reported in the 0.0.93 review).
func TestAlbumAssociationRejectsStaleGroupingFacts(t *testing.T) {
	c, ctx, l, items, work := albumAssociationFixture(t)
	t.Cleanup(func() { catalogueProjectedHook = nil })
	catalogueProjectedHook = func(kind string) {
		if kind != "music" {
			return
		}
		catalogueProjectedHook = nil
		md := *items[1].Metadata
		md.Album = "Un autre album"
		if err := c.saveMetadata(ctx, items[1], md); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.associateAlbumGroup(ctx, items, items[0].ID, work); !errors.Is(err, errAlbumFilesChanged) {
		t.Fatal("stale grouping accepted", err)
	}
	if links := albumLinks(t, c); len(links) != 0 {
		t.Fatal("stale grouping committed", links)
	}
	// A file appearing during grouping could have joined the group.
	listed := getItems(t, c)
	catalogueProjectedHook = func(kind string) {
		if kind != "music" {
			return
		}
		catalogueProjectedHook = nil
		putFile(t, l.Path, "late.flac", "late")
		if _, err := c.scan(ctx, l, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.associateAlbumGroup(ctx, listed, listed[0].ID, work); !errors.Is(err, errAlbumFilesChanged) {
		t.Fatal("grouping without a new file accepted", err)
	}
	if links := albumLinks(t, c); len(links) != 0 {
		t.Fatal("association with a new file committed", links)
	}
}

// Rights are read from the database when writing, not from the session
// snapshot taken at the start of the request.
func TestAlbumAssociationUsesCurrentRights(t *testing.T) {
	c, _, l, items, work := albumAssociationFixture(t)
	t.Cleanup(func() { catalogueProjectedHook = nil })
	listener := account{ID: "listener", Name: "Listener", Kinds: []string{"music"}, Libraries: map[string]libraryGrant{l.ID: {View: true, Edit: true}}}
	storeAccount(t, c, listener)
	user := context.WithValue(context.Background(), identityKey{}, &identity{account: listener})
	for _, revoked := range []account{
		{ID: listener.ID, Name: listener.Name, Kinds: listener.Kinds, Libraries: map[string]libraryGrant{l.ID: {View: true}}},
		{ID: listener.ID, Name: listener.Name, Kinds: listener.Kinds, Libraries: map[string]libraryGrant{}},
		{ID: listener.ID, Name: listener.Name, Kinds: listener.Kinds, Libraries: listener.Libraries, Disabled: true},
	} {
		storeAccount(t, c, listener)
		catalogueProjectedHook = func(kind string) {
			if kind == "music" {
				catalogueProjectedHook = nil
				storeAccount(t, c, revoked)
			}
		}
		if _, err := associate(t, c, user, items[0].ID, work); !errors.Is(err, errAlbumRightsChanged) {
			t.Fatal("revoked rights accepted", revoked, err)
		}
		if links := albumLinks(t, c); len(links) != 0 {
			t.Fatal("revoked rights committed", links)
		}
	}
	// A session revoked during grouping stops the write too.
	storeAccount(t, c, listener)
	if _, err := c.db.Exec(`INSERT INTO sessions(id,user_id,csrf,expires) VALUES('album-session',?,'csrf',unixepoch()+3600)`, listener.ID); err != nil {
		t.Fatal(err)
	}
	signed := context.WithValue(context.Background(), identityKey{}, &identity{account: listener, Session: "album-session"})
	if n, err := associate(t, c, signed, items[0].ID, work); err != nil || n != 2 {
		t.Fatal("live session refused", n, err)
	}
	if _, err := c.db.Exec(`DELETE FROM album_links`); err != nil {
		t.Fatal(err)
	}
	catalogueProjectedHook = func(kind string) {
		if kind == "music" {
			catalogueProjectedHook = nil
			if _, err := c.db.Exec(`DELETE FROM sessions WHERE id='album-session'`); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := associate(t, c, signed, items[0].ID, work); !errors.Is(err, errAlbumRightsChanged) {
		t.Fatal("revoked session accepted", err)
	}
	if links := albumLinks(t, c); len(links) != 0 {
		t.Fatal("revoked session committed", links)
	}
}

// End to end: an administrator removes the edit right through the accounts
// API while the association is grouping; the route refuses and writes nothing.
func TestAlbumAssociationRouteRightsRevokedBeforeWrite(t *testing.T) {
	c, ctx, l, items, work := albumAssociationFixture(t)
	mods, _ := enabledModules("video,music")
	h := newHandler(fstest.MapFS{"index.html": {Data: []byte("ui")}}, mods, c)
	a, err := c.account(ctx, "test-user")
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err = c.issueSession(w, httptest.NewRequest("GET", "http://127.0.0.1", nil), a); err != nil {
		t.Fatal(err)
	}
	var session struct{ Token string }
	if err = json.Unmarshal(w.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	admin := &accountClient{t: t, h: h, cookie: w.Result().Cookies()[0], token: session.Token}
	u, _ := admin.create("AlbumListener", accountTestPassword, map[string]libraryGrant{l.ID: {View: true, Edit: true}})
	user := &accountClient{t: t, h: h}
	user.enter("login", map[string]string{"name": "AlbumListener", "password": accountTestPassword})
	t.Cleanup(func() { catalogueProjectedHook = nil })
	catalogueProjectedHook = func(kind string) {
		if kind != "music" {
			return
		}
		catalogueProjectedHook = nil
		u.Libraries[l.ID] = libraryGrant{View: true}
		if r := admin.request("PUT", "/api/v1/accounts/"+u.ID, map[string]any{"account": u, "password": ""}); r.Code != 200 {
			t.Fatalf("revoke: %d %s", r.Code, r.Body.String())
		}
	}
	r := user.request("POST", "/api/v1/music/associate", map[string]string{"mediaId": items[0].ID, "workId": work})
	if r.Code != 403 {
		t.Fatalf("revoked rights: HTTP %d %s", r.Code, r.Body.String())
	}
	if links := albumLinks(t, c); len(links) != 0 {
		t.Fatal("revoked rights committed", links)
	}
}
