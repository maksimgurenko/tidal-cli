package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
)

func reportFixture(t *testing.T) catalogFixture {
	t.Helper()
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		switch r.URL.Path {
		case "/v2/playlists/p7":
			fmt.Fprint(w, playlistMeta)
		case "/v2/playlists/p8":
			fmt.Fprint(w, strings.ReplaceAll(playlistMeta, "p7", "p8"))
		case "/v2/playlists/p7/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"A","meta":{"itemId":"e1"}},{"type":"tracks","id":"B"},{"type":"tracks","id":"A","meta":{"itemId":"e3"}}],
 "included":[{"type":"tracks","id":"A","attributes":{"duration":"PT4M","releaseDate":"1999-02-03","bpm":110,"key":"D","explicit":false,"mediaTags":[]},"relationships":{"artists":{"data":[{"type":"artists","id":"a"}]}}},
 {"type":"artists","id":"a","attributes":{"name":"Alpha"}},
 {"type":"tracks","id":"B","attributes":{"duration":"PT4M"},"relationships":{"artists":{"data":[{"type":"artists","id":"a"},{"type":"artists","id":"b"}]}}}]}`)
		case "/v2/playlists/p8/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"B"},{"type":"tracks","id":"C"}]}`)
		default:
			t.Error(r.URL)
		}
	})
	f.setup(t)
	return f
}

func TestH01ToH08Reports(t *testing.T) {
	f := reportFixture(t)
	for _, tc := range []struct{ cmd, want string }{
		{"summary p7", `{"playlistId":"p7","duration":720,"partialDuration":false,"trackCount":3,"artistCount":2,"repeatCount":1,"otherCounts":{}}`},
		{"tempo p8", `{"playlistId":"p8","known":0,"trackCount":2,"min":null,"median":null,"mean":null,"max":null}`},
		{"tempo p7 --by-position", `{"playlistId":"p7","positions":[{"position":1,"bpm":110},{"position":2,"bpm":null},{"position":3,"bpm":110}]}`},
		{"artists p7", `{"playlistId":"p7","trackCount":3,"artists":[{"id":"a","name":"Alpha","count":3,"percent":100},{"id":"b","name":null,"count":1,"percent":33.333333333333336}]}`},
		{"releases p7", `{"playlistId":"p7","decades":[{"decade":1990,"count":2},{"decade":null,"count":1}]}`},
		{"compare p7 p8", `{"leftId":"p7","rightId":"p8","shared":["B"],"leftOnly":["A"],"rightOnly":["C"],"overlap":0.3333333333333333}`},
		{"reuse p7 p8", `{"playlistIds":["p7","p8"],"tracks":[{"id":"B","playlistIds":["p7","p8"],"count":2},{"id":"A","playlistIds":["p7"],"count":1},{"id":"C","playlistIds":["p8"],"count":1}]}`},
		{"coverage p7 --fields explicit,quality,moods", `{"playlistId":"p7","trackCount":3,"known":{"explicit":2,"quality":2,"moods":0},"entries":[{"position":1,"entryId":"e1","missing":["moods"]},{"position":2,"entryId":null,"missing":["explicit","quality","moods"]},{"position":3,"entryId":"e3","missing":["moods"]}]}`},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			args := strings.Fields("analyze " + tc.cmd + " --json")
			out, _ := f.run(t, 0, args...)
			got := showResult(t, out, args[1], 1)
			var want cli.Row
			if json.Unmarshal([]byte(tc.want), &want) != nil || got.Status != "ok" || !reflect.DeepEqual(got.Data[0], want) {
				t.Fatal(out)
			}
		})
	}
}

func TestH03H08ReportsSmoke(t *testing.T) {
	f := reportFixture(t)
	out, _ := f.run(t, 0, "analyze", "tempo", "p7", "--by-position")
	t.Log(out)
	if strings.Join(strings.Fields(out), " ") != `Playlist "p7" POSITION BPM 1 110 2 unknown 3 110` {
		t.Fatal(out)
	}
	out, _ = f.run(t, 0, "analyze", "coverage", "p7", "--fields", "bpm,key", "--json")
	t.Log(out)
	if !strings.Contains(out, `"known":{"bpm":2,"key":2}`) || !strings.Contains(out, `"missing":["bpm","key"],"position":2`) || strings.Count(out, `"missing":[]`) != 2 {
		t.Fatal(out)
	}
}

func TestH01H06IncompleteReports(t *testing.T) {
	base := entryFixture(t, true)
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page[cursor]") == "two" {
			w.Header().Set("Retry-After", "23")
			w.WriteHeader(429)
			return
		}
		base(w, r)
	})
	f.setup(t)
	out, diag := f.run(t, 6, "analyze", "compare", "p7", "p8", "--json")
	got := showResult(t, out, "compare", 0)
	if got.Status != "incomplete" || len(got.Issues) != 2 || !strings.Contains(diag, "23 seconds") {
		t.Fatal(out, diag)
	}
	out, _ = f.run(t, 6, "analyze", "summary", "p7", "--json")
	got = showResult(t, out, "summary", 1)
	if got.Status != "incomplete" || got.Data[0]["partialDuration"] != true || got.Data[0]["trackCount"] != float64(2) {
		t.Fatal(out)
	}
}
