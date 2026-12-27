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
		"playlist list", "playlist entries", "playlist find", "artist releases", "album tracks",
		"similar", "similar track", "similar artist", "similar album", "radio", "recommend", "mix list", "mix tracks", "mix tracks new-release",
		"analyze summary", "analyze tempo", "analyze artists", "analyze releases", "analyze compare",
		"analyze reuse", "analyze coverage", "analyze duplicates", "analyze availability", "analyze alternatives",
		"select", "select album", "select playlist", "select similar")
}

func TestT51DisabledVariants(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	rt.Gates = buildPolicy()
	// Read scopes pass policy and reach the terminal requirement.
	directoryRun(t, rt, 3, "auth", "login", "--access", "playlists.read,collection.read", "--no-prompt")
	for _, args := range []string{
		"auth login --access playlists.write", "auth login --access playlists.read,collection.write",
		"recommend track:101 playlist:p7", "recommend https://tidal.com/playlist/p7",
		"mix tracks daily", "mix tracks discovery", "mix tracks m1",
		"collection list track", "collection check track:101",
		"select --from favorites", "select --from artist:7",
		"select --from playlist:p4 --exclude favorites", "select --from similar:101 --exclude artist:7",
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
		case "/v2/artists/7/relationships/similarArtists":
			fmt.Fprint(w, `{"data":[{"type":"artists","id":"8"}]}`)
		case "/v2/albums/31/relationships/similarAlbums":
			fmt.Fprint(w, `{"data":[{"type":"albums","id":"32"}]}`)
		case "/v2/tracks/101/relationships/radio", "/v2/artists/7/relationships/radio":
			fmt.Fprint(w, `{"data":[{"type":"playlists","id":"r1"}]}`)
		case "/v2/playlists/r1/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"104"}]}`)
		case "/v2/playlists/repeat/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"a"}},{"type":"tracks","id":"101","meta":{"itemId":"b"}}],
"included":[{"type":"tracks","id":"101","attributes":{"isrc":"USABC2400001"}}]}`)
		case "/v2/tracks":
			if r.URL.Query().Get("filter[isrc]") != "USABC2400001" {
				t.Error("unexpected recording lookup")
			}
			fmt.Fprint(w, `{"data":[]}`)
		case "/v2/searchResults":
			fmt.Fprint(w, runTracks)
		case "/v2/playlists/restricted":
			if r.Header.Get("Authorization") != "Bearer "+fakeAppToken {
				t.Error("personal fallback")
			}
			w.WriteHeader(403)
			fmt.Fprint(w, `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`)
		case "/v2/playlists", "/v2/userCollectionPlaylists/me/relationships/items", "/v2/playlists/p7/relationships/items", "/v2/playlists/p8/relationships/items", "/v2/playlists/p9/relationships/items":
			directory(w, r)
		default:
			catalog(w, r)
		}
	}, counts, "playlists.read", "collection.read")
	rt.Gates = buildPolicy()
	for _, cmd := range []string{"show playlist:restricted", "playlist entries restricted", "analyze summary restricted"} {
		_, diag := directoryRun(t, rt, 1, strings.Fields(cmd)...)
		if !strings.Contains(diag, "UNAVAILABLE") {
			t.Fatal(diag)
		}
	}
	for _, args := range []string{"select --from playlist:restricted", "select --from album:31 --exclude playlist:restricted"} {
		_, diag := directoryRun(t, rt, 1, strings.Fields(args+" --json")...)
		if !strings.Contains(diag, "error[UNAVAILABLE] playlist restricted fallback") || counts.refresh.Load() != 0 {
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
	if err := db.SaveRules(ctx, "u1", "Blocked", strings.Fields("--from album:31 --exclude favorites")); err != nil {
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
		{"similar artist:7", 1}, {"similar https://listen.tidal.com/browse/album/31", 1},
		{"radio artist:7", 1}, {"radio track:101", 1}, {"playlist find 101", 3},
		{"analyze summary p4", 1}, {"analyze coverage p4 --fields bpm,key", 1},
		{"analyze tempo p4", 1}, {"analyze releases p4", 1}, {"analyze artists p4", 1},
		{"analyze compare p4 repeat", 1}, {"analyze reuse p4 repeat", 1},
		{"analyze availability p4", 1}, {"analyze duplicates repeat", 1},
		{"select --from album:31 --exclude album:32", 2},
		{"select --from playlist:p4 --exclude similar:101", 4},
		{"select --from similar:101 --exclude playlist:p4", 0},
		{"select --from playlist:p4 --from similar:101 --count 2 --save-rules Both", 2},
		{"select --rules Both --fields id", 2},
		{"select --from album:31 --count 1 --save-rules Album", 1}, {"select --rules Album --fields id", 1},
	} {
		result, _ := directoryRun(t, rt, 0, strings.Fields(tc.args+" --json")...)
		if len(result.Data) != tc.n {
			t.Fatal(tc.args, result)
		}
	}
	alternatives, _ := directoryRun(t, rt, 0, "analyze", "alternatives", "repeat", "--position", "1", "--json")
	if len(alternatives.Data) != 1 || alternatives.Data[0]["entryId"] != "a" {
		t.Fatal(alternatives)
	}
	if candidates, ok := alternatives.Data[0]["candidates"].([]any); !ok || len(candidates) != 0 {
		t.Fatal(alternatives)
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
