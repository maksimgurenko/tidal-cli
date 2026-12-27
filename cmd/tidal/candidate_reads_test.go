//go:build !validation

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"tidal-cli/internal/store"
)

func TestT51ReadCandidate(t *testing.T) {
	checkCandidate(t,
		"auth setup", "auth login", "auth status",
		"search track", "search track --isrc", "search artist", "search album", "search playlist", "suggest", "show",
		"playlist list", "playlist entries", "artist releases", "album tracks",
		"similar", "similar track", "recommend", "mix list", "mix tracks", "mix tracks new-release",
		"select", "select album")
}

func TestT51DisabledVariants(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	rt.Gates = buildPolicy()
	// Read scopes pass policy and reach the terminal requirement.
	directoryRun(t, rt, 3, "auth", "login", "--access", "playlists.read,collection.read", "--no-prompt")
	for _, args := range []string{
		"auth login --access playlists.write", "auth login --access playlists.read,collection.write",
		"similar artist:7", "similar https://listen.tidal.com/browse/album/31",
		"recommend track:101 playlist:p7", "recommend https://tidal.com/playlist/p7",
		"mix tracks daily", "mix tracks discovery", "mix tracks m1",
		"radio artist:7", "radio track:101", "playlist find 101", "collection list track", "collection check track:101",
		"select --from favorites", "select --from artist:7", "select --from similar:101", "select --from playlist:p7",
		"select --from album:31 --exclude playlist:p7", "select --from album:31 --exclude similar:101",
	} {
		_, diag := directoryRun(t, rt, 1, strings.Fields(args)...)
		if !strings.Contains(diag, "error[UNAVAILABLE]") {
			t.Fatal(args, diag)
		}
	}
}

func TestT51ReadPolicySmoke(t *testing.T) {
	counts := new(sessionCounts)
	catalog := selectionAPI(t)
	directory := directoryFixture(t, "")
	rt := countedPersonalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/searchResults":
			fmt.Fprint(w, runTracks)
		case "/v2/playlists/restricted":
			if r.Header.Get("Authorization") != "Bearer "+fakeAppToken {
				t.Error("personal fallback")
			}
			w.WriteHeader(403)
			fmt.Fprint(w, `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`)
		case "/v2/playlists", "/v2/userCollectionPlaylists/me/relationships/items", "/v2/playlists/p8/relationships/items":
			directory(w, r)
		default:
			catalog(w, r)
		}
	}, counts, "playlists.read", "collection.read")
	rt.Gates = buildPolicy()
	for _, cmd := range []string{"show playlist:restricted", "playlist entries restricted"} {
		_, diag := directoryRun(t, rt, 1, strings.Fields(cmd)...)
		if !strings.Contains(diag, "UNAVAILABLE") {
			t.Fatal(diag)
		}
	}
	multi, _ := directoryRun(t, rt, 6, "show", "playlist:p4", "playlist:restricted", "--json")
	if len(multi.Data) != 2 || multi.Data[0]["resolved"] != true || multi.Data[1]["resolved"] != false || counts.refresh.Load() != 0 {
		t.Fatal(multi)
	}
	ctx := t.Context()
	db, err := store.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveRules(ctx, "u1", "Blocked", strings.Fields("--from album:31 --exclude similar:101")); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before := counts.app.Load()
	_, diag := directoryRun(t, rt, 1, "select", "--rules", "Blocked")
	if !strings.Contains(diag, "UNAVAILABLE") || counts.refresh.Load() != 0 || counts.app.Load() != before {
		t.Fatal(diag)
	}
	for _, tc := range []struct {
		args string
		n    int
	}{
		{"auth status", 1}, {"search track Run", 2}, {"recommend track:101 track:102 --all", 1}, {"playlist list --scope owned --all", 2},
		{"playlist entries https://tidal.com/playlist/p4 --all", 6},
		{"album tracks 31 --all", 2}, {"artist releases 7 --all", 2}, {"similar track:101 --all", 2},
		{"select --from album:31 --exclude album:32", 2},
		{"select --from album:31 --count 1 --save-rules Album", 1}, {"select --rules Album --fields id", 1},
	} {
		result, _ := directoryRun(t, rt, 0, strings.Fields(tc.args+" --json")...)
		if len(result.Data) != tc.n {
			t.Fatal(tc.args, result)
		}
	}
	directoryRun(t, rt, 0, "playlist", "entries", "name:Morning Gym", "--all", "--json")
	mixes := mixFixture(t, false)
	mixes.Gates = buildPolicy()
	runMix(t, mixes, 0, "list", "--all")
	rows, _ := runMix(t, mixes, 0, "tracks", "new-release", "--all")
	if len(rows.Data) != 3 || rows.Data[2]["mixId"] != "new" {
		t.Fatal(rows)
	}
}
