package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"tidal-cli/internal/cli"
)

const playlistMeta = `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym"}}}`

func entryFixture(t *testing.T, fail bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/v2/playlists/p7":
			if q.Get("include") != "owners" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, playlistMeta)
		case "/v2/playlists/p7/relationships/items":
			if !slices.Contains(q["include"], "items") || !slices.Contains(q["include"], "items.usageRules") {
				t.Error(r.URL)
			}
			switch q.Get("page[cursor]") {
			case "":
				fmt.Fprint(w, `{"data":[
    {"type":"videos","id":"101","meta":{"itemId":"v"}},
    {"type":"tracks","id":"101","meta":{"itemId":"e71"}},
    {"type":"podcasts","id":"103","meta":{"accessLimitation":"restricted"}},
    {"type":"tracks","id":"104","meta":{"itemId":"e72"}}],
    "included":[{"type":"tracks","id":"104","relationships":{"usageRules":{"data":{"type":"usageRules","id":"R"}}}},
    {"type":"usageRules","id":"R","attributes":{"countryCode":"MX","subscription":[]}},
    {"type":"tracks","id":"101","attributes":{"title":"Run"}},
    {"type":"videos","id":"101","attributes":{"title":"Clip","duration":"PT2M"}}],
    "links":{"next":"?page[cursor]=two"}}`)
			case "two":
				if fail {
					w.WriteHeader(503)
					return
				}
				fmt.Fprint(w, `{"data":[{"type":"tracks","id":"105"},{"type":"tracks","id":"106"},{"type":"tracks","id":"107"},{"type":"tracks","id":"108"}],"links":{"next":"?page[cursor]=three"}}`)
			case "three":
				fmt.Fprint(w, `{"data":[{"type":"tracks","id":"109"},{"type":"tracks","id":"110"},{"type":"tracks","id":"111"},{"type":"tracks","id":"101","meta":{"itemId":"e73"}}],"included":[{"type":"tracks","id":"101","attributes":{"title":"Run"}}]}`)
			default:
				t.Error(r.URL)
			}
		default:
			t.Error(r.URL)
		}
	}
}

func TestD04D05D06D08EntriesSmoke(t *testing.T) {
	f := newCatalogFixture(t, entryFixture(t, false))
	f.setup(t)
	args := strings.Fields("playlist entries p7 --track 101 --all --fields position,entryId,id,title")
	out, _ := f.run(t, 0, args...)
	if !strings.Contains(out, "e71") || !strings.Contains(out, "e73") || strings.Contains(out, "e72") {
		t.Fatal(out)
	}
	hits := f.page(t, "entry", args...)
	want := []cli.Row{{"position": float64(2), "entryId": "e71", "id": "101", "title": "Run"}, {"position": float64(12), "entryId": "e73", "id": "101", "title": "Run"}}
	if !reflect.DeepEqual(hits.Data, want) || hits.Page.Next != nil {
		t.Fatal(hits)
	}
	all := f.page(t, "entry", "playlist", "entries", "https://listen.tidal.com/browse/playlist/p7", "--all")
	rows := all.Data
	if len(rows) != 12 || rows[0]["type"] != "video" || rows[0]["title"] != "Clip" || rows[0]["duration"] != float64(120) || rows[2]["type"] != "podcasts" || rows[2]["entryId"] != nil || rows[2]["accessLimitation"] != "restricted" || rows[3]["availability"] != "unavailable" {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if row["position"] != float64(i+1) || row["playlistId"] != "p7" {
			t.Fatal(row)
		}
	}
	first := f.page(t, "entry", "playlist", "entries", "p7", "--limit", "1", "--track", "track:101")
	if first.Page.Next == nil {
		t.Fatal(first)
	}
	second := f.page(t, "entry", "playlist", "entries", "p7", "--limit", "1", "--track", "track:101", "--cursor", *first.Page.Next)
	if len(second.Data) != 1 || second.Data[0]["position"] != float64(12) {
		t.Fatal(second)
	}
}

func TestD05InterruptedEntries(t *testing.T) {
	f := newCatalogFixture(t, entryFixture(t, true))
	f.setup(t)
	out, _ := f.run(t, 6, "playlist", "entries", "p7", "--all", "--json")
	var result cli.Result
	if json.Unmarshal([]byte(out), &result) != nil || result.Page == nil || result.Page.Complete || result.Page.Next == nil || len(result.Data) != 4 || result.Status != "incomplete" || len(result.Issues) != 1 || result.Issues[0].Input != "playlist:p7" {
		t.Fatal(out)
	}
}

func TestD08RestrictedPlaylist(t *testing.T) {
	for _, grant := range []bool{false, true} {
		var scopes []string
		if grant {
			scopes = []string{"playlists.read"}
		}
		var app, user atomic.Int32
		items := entryFixture(t, false)
		rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Query().Get("countryCode") != "MX" {
				t.Error(r.URL)
			}
			switch r.Header.Get("Authorization") {
			case "Bearer " + fakeAppToken:
				app.Add(1)
				if r.URL.Path != "/v2/playlists/p7" {
					t.Error(r.URL)
				}
				w.WriteHeader(403)
				fmt.Fprint(w, `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`)
			case "Bearer " + fixtureUserToken:
				user.Add(1)
				items(w, r)
			default:
				t.Error("unexpected credential")
			}
		}, scopes...)
		var out, diag bytes.Buffer
		code := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, strings.Fields("playlist entries playlist:p7 --all --json"))
		if app.Load() != 1 {
			t.Fatal(app.Load())
		}
		if grant {
			if code != 0 || user.Load() != 4 || diag.Len() != 0 || !strings.Contains(out.String(), "e73") {
				t.Fatal(code, diag.String(), user.Load())
			}
		} else if code != 3 || user.Load() != 0 || out.Len() != 0 || diag.Len() == 0 {
			t.Fatal(code, diag.String(), user.Load())
		}
	}
}
