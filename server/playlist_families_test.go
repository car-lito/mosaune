package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
	"testing/fstest"
)

// Which files playlists accept is a family declaration: declaring films (and
// not music) for playlists changes what can be saved; without a declaration
// the playlist routes are gone.
func TestPlaylistsFollowFamilyDeclarations(t *testing.T) {
	c, _ := testCatalog(t)
	ctx := testContext(context.Background())
	music, films := t.TempDir(), t.TempDir()
	putFile(t, music, "Chanson.flac", "x")
	putFile(t, films, "Film.mp4", "x")
	for _, l := range []library{{Kind: "music", Path: music}, {Kind: "films", Path: films}} {
		if _, err := c.scan(ctx, l, true); err != nil {
			t.Fatal(err)
		}
	}
	var track, movie media
	for _, m := range getItems(t, c) {
		if m.Kind == "music" {
			track = m
		} else {
			movie = m
		}
	}
	withQueuedFamilies(t, map[string]module{
		"video": {ID: "video", Name: "Films et séries", Kinds: []string{"films", "series"}, Playlists: []string{"films"}},
		"music": {ID: "music", Name: "Musique", Kinds: []string{"music"}},
	})
	h, token := handlerFor(t, c, "video,music")
	if r := call(t, h, "POST", "/api/v1/music/playlists", token, playlistInput{Name: "Films", TrackIDs: []string{movie.ID}}); r.Code != 201 {
		t.Fatal("declared kind refused", r.Code, r.Body.String())
	}
	if r := call(t, h, "POST", "/api/v1/music/playlists", token, playlistInput{Name: "Musique", TrackIDs: []string{track.ID}}); r.Code != 400 {
		t.Fatal("undeclared kind accepted", r.Code, r.Body.String())
	}
	withQueuedFamilies(t, map[string]module{
		"video": {ID: "video", Name: "Films et séries", Kinds: []string{"films", "series"}},
		"music": {ID: "music", Name: "Musique", Kinds: []string{"music"}},
	})
	if r := call(t, h, "GET", "/api/v1/music/playlists", "", nil); r.Code == 200 {
		t.Fatal("playlists without a declaring family", r.Code)
	}
	source, err := os.ReadFile("music.go")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`'(music|films|series)'|allowed\("music"\)`).Match(source) {
		t.Fatal("music.go still writes the accepted kind")
	}
}

// An administrator removes the account's access through the accounts API
// between the request's checks and the write: nothing is saved.
func TestPlaylistSaveUsesCurrentRights(t *testing.T) {
	c, ctx, l, items, _ := albumAssociationFixture(t)
	h := newHandler(fstest.MapFS{"index.html": {Data: []byte("ui")}}, mustModules(t, "video,music"), c)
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
	u, _ := admin.create("PlaylistListener", accountTestPassword, map[string]libraryGrant{l.ID: {View: true}})
	user := &accountClient{t: t, h: h}
	user.enter("login", map[string]string{"name": "PlaylistListener", "password": accountTestPassword})
	if r := user.request("POST", "/api/v1/music/playlists", playlistInput{Name: "Avant", TrackIDs: []string{items[0].ID}}); r.Code != 201 {
		t.Fatal("allowed save refused", r.Code, r.Body.String())
	}
	t.Cleanup(func() { playlistSaveHook = nil })
	playlistSaveHook = func() {
		playlistSaveHook = nil
		u.Libraries = map[string]libraryGrant{}
		if r := admin.request("PUT", "/api/v1/accounts/"+u.ID, map[string]any{"account": u, "password": ""}); r.Code != 200 {
			t.Fatalf("revoke: %d %s", r.Code, r.Body.String())
		}
	}
	if r := user.request("POST", "/api/v1/music/playlists", playlistInput{Name: "Après", TrackIDs: []string{items[0].ID}}); r.Code != 403 {
		t.Fatal("revoked rights saved", r.Code, r.Body.String())
	}
	var count int
	if err = c.db.QueryRow(`SELECT COUNT(*) FROM playlists WHERE owner=?`, u.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("playlist written after revocation", count, err)
	}
}

func mustModules(t *testing.T, value string) []module {
	t.Helper()
	mods, err := enabledModules(value)
	if err != nil {
		t.Fatal(err)
	}
	return mods
}
