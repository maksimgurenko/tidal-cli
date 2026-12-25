package main

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"

	"tidal-cli/internal/cli"
)

func TestC10C11C12C13RecommendSmoke(t *testing.T) {
	var changed, failed atomic.Bool
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/playlists/p":
			io.WriteString(w, `{"data":{"type":"playlists","id":"p"}}`)
		case "/v2/playlists/p/relationships/items":
			io.WriteString(w, `{"data":[{"type":"tracks","id":"101"},{"type":"tracks","id":"102"}]}`)
		case "/v2/tracks/101/relationships/similarTracks":
			io.WriteString(w, `{"data":[{"type":"tracks","id":"X"},{"type":"tracks","id":"Y"},{"type":"tracks","id":"102"}],"included":[{"type":"tracks","id":"Y","relationships":{"artists":{"data":[{"type":"artists","id":"1"},{"type":"artists","id":"7"}]}}}]}`)
		case "/v2/tracks/102/relationships/similarTracks":
			if r.URL.Query().Has("page[cursor]") {
				if failed.Load() {
					w.WriteHeader(503)
					return
				}
				if changed.Load() {
					io.WriteString(w, `{"data":[]}`)
					return
				}
				io.WriteString(w, `{"data":[{"type":"tracks","id":"X"}]}`)
				return
			}
			io.WriteString(w, `{"data":[{"type":"tracks","id":"Z"}],"included":[{"type":"tracks","id":"Z","relationships":{"artists":{"data":[{"type":"artists","id":"8"}]}}}],"links":{"next":"?page[cursor]=2"}}`)
		case "/v2/tracks/103/relationships/similarTracks":
			w.WriteHeader(503)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	})
	f.setup(t)
	all := f.page(t, "track", "recommend", "track:101", "track:102", "--all")
	if len(all.Data) != 3 || all.Data[0]["id"] != "X" || all.Data[1]["id"] != "Y" || all.Data[2]["id"] != "Z" || !reflect.DeepEqual(all.Data[0]["seeds"], []any{"track:101", "track:102"}) {
		t.Fatal(all)
	}
	args := []string{"recommend", "track:101", "track:102", "--limit", "1"}
	first := f.page(t, "track", args...)
	page := first
	var rows []cli.Row
	for i := 0; i < 3; i++ {
		if len(page.Data) != 1 {
			t.Fatal(page)
		}
		rows = append(rows, page.Data...)
		if page.Page.Next == nil {
			break
		}
		page = f.page(t, "track", append(args, "--cursor", *page.Page.Next)...)
	}
	if !reflect.DeepEqual(rows, all.Data) || page.Page.Next != nil {
		t.Fatal(rows)
	}
	filtered := f.page(t, "track", "recommend", "playlist:p", "--exclude-artist", "artist:8", "--exclude-artist", "7", "--fields", "id,seeds")
	if !reflect.DeepEqual(filtered.Data, []cli.Row{{"id": "X", "seeds": []any{"track:101", "track:102"}}}) {
		t.Fatal(filtered)
	}
	changed.Store(true)
	f.run(t, 5, append(args, "--cursor", *first.Page.Next, "--json")...)
	failed.Store(true)
	for source, command := range map[string][]string{
		"track:103": {"recommend", "track:103", "--json"},
		"track:102": append(args, "--cursor", *first.Page.Next, "--json"),
	} {
		out, _ := f.run(t, 6, command...)
		var partial cli.Result
		if json.Unmarshal([]byte(out), &partial) != nil || partial.Status != "incomplete" || partial.Page.Complete || partial.Page.Next != nil || len(partial.Issues) != 1 || partial.Issues[0].Input != source || len(partial.Data) != 0 {
			t.Fatal(out)
		}
	}
}
