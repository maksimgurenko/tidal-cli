package main

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"tidal-cli/internal/cli"
)

func discoveryFixture(t *testing.T) catalogFixture {
	t.Helper()
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		next := q.Get("page[cursor]") == "2"
		switch r.URL.Path {
		case "/v2/artists/7/relationships/albums":
			if next {
				io.WriteString(w, `{"data":[{"type":"albums","id":"32"},{"type":"albums","id":"33"}],"included":[{"type":"albums","id":"32","attributes":{"title":"Song","type":"SINGLE"}}]}`)
				return
			}
			io.WriteString(w, `{"data":[{"type":"albums","id":"31"}],"included":[{"type":"albums","id":"31","attributes":{"title":"Album","type":"ALBUM"}}],"links":{"next":"?page[cursor]=2"}}`)
		case "/v2/albums/31/relationships/items", "/v2/playlists/r1/relationships/items":
			if !slices.Contains(q["include"], "items.usageRules") {
				t.Error("missing streaming rules")
			}
			if next {
				io.WriteString(w, `{"meta":{"revision":"a"},"data":[{"type":"tracks","id":"101"}]}`)
				return
			}
			io.WriteString(w, `{"meta":{"revision":"a"},"data":[{"type":"tracks","id":"102"},{"type":"videos","id":"vid"}],"links":{"next":"?page[cursor]=2"}}`)
		case "/v2/tracks/101/relationships/radio":
			io.WriteString(w, `{"data":[{"type":"playlists","id":"r1"},{"type":"playlists","id":"r2"}]}`)
		case "/v2/artists/7/relationships/radio":
			io.WriteString(w, `{"data":[{"type":"playlists","id":"r2"}]}`)
		case "/v2/playlists/r2/relationships/items":
			io.WriteString(w, `{"meta":{"revision":"b"},"data":[{"type":"tracks","id":"103"}]}`)
		case "/v2/tracks/101/relationships/similarTracks":
			if !slices.Contains(q["include"], "similarTracks.artists") {
				t.Error("missing credits")
			}
			if next {
				w.WriteHeader(503)
				return
			}
			io.WriteString(w, `{"data":[{"type":"tracks","id":"103"}],"links":{"next":"?page[cursor]=2"}}`)
		case "/v2/artists/7/relationships/similarArtists":
			io.WriteString(w, `{"data":[{"type":"artists","id":"8"}]}`)
		case "/v2/albums/31/relationships/similarAlbums":
			if !slices.Contains(q["include"], "similarAlbums.artists") {
				t.Error("missing credits")
			}
			io.WriteString(w, `{"data":[{"type":"albums","id":"33"}],"included":[{"type":"artists","id":"7","attributes":{"name":"Ada"}},{"type":"albums","id":"33","relationships":{"artists":{"data":[{"type":"artists","id":"7"}]}}}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	f.setup(t)
	return f
}

func TestC04C06DiscoverySmoke(t *testing.T) {
	f := discoveryFixture(t)
	releases := f.page(t, "album", "artist", "releases", "artist:7", "--all")
	if len(releases.Data) != 3 || releases.Data[0]["title"] != "Album" || releases.Data[1]["title"] != "Song" || releases.Data[2]["title"] != nil {
		t.Fatal(releases)
	}
	tracks := f.page(t, "track", "album", "tracks", releases.Data[0]["id"].(string), "--fields", "id")
	if !reflect.DeepEqual(tracks.Data, []cli.Row{{"id": "102"}, {"id": "101"}}) {
		t.Fatal(tracks)
	}
	radio := f.page(t, "track", "radio", "https://listen.tidal.com/browse/track/101", "--limit", "2")
	if len(radio.Data) != 2 || radio.Data[0]["id"] != "102" || radio.Data[1]["id"] != "101" || radio.Data[1]["stationId"] != "r1" || !reflect.DeepEqual(radio.Data[0]["seeds"], []any{"track:101"}) || radio.Page.Next == nil {
		t.Fatal(radio)
	}
	rest := f.page(t, "track", "radio", "track:101", "--limit", "2", "--cursor", *radio.Page.Next)
	if len(rest.Data) != 1 || rest.Data[0]["stationId"] != "r2" || rest.Data[0]["id"] != "103" || rest.Page.Next != nil {
		t.Fatal(rest)
	}
	artist := f.page(t, "track", "radio", "artist:7", "--fields", "id,stationId,seeds")
	if !reflect.DeepEqual(artist.Data, []cli.Row{{"id": "103", "stationId": "r2", "seeds": []any{"artist:7"}}}) {
		t.Fatal(artist)
	}
}

func TestC01C02C03Similar(t *testing.T) {
	f := discoveryFixture(t)
	for _, tc := range []struct{ kind, seed, id string }{{"track", "track:101", "103"}, {"artist", "artist:7", "8"}, {"album", "album:31", "33"}} {
		result := f.page(t, tc.kind, "similar", tc.seed, "--limit", "1")
		if len(result.Data) != 1 || result.Data[0]["id"] != tc.id || !reflect.DeepEqual(result.Data[0]["seeds"], []any{tc.seed}) {
			t.Fatal(result)
		}
		if tc.kind == "album" && !reflect.DeepEqual(result.Data[0]["artists"], []any{"Ada"}) {
			t.Fatal(result)
		}
	}
	out, _ := f.run(t, 6, "similar", "track:101", "--all", "--json")
	var partial cli.Result
	if json.Unmarshal([]byte(out), &partial) != nil || partial.Status != "incomplete" || partial.Page.Complete || len(partial.Issues) != 1 || len(partial.Data) != 1 {
		t.Fatal(out)
	}
	f.run(t, 2, "similar", "playlist:p")
	f.run(t, 2, "radio", "album:31")
	f.run(t, 2, "album", "tracks", "artist:7")
	f.run(t, 2, "artist", "releases", "track:101")
}
