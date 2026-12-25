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

// One detail per distinct ID, even if multiple linkage rows refer to it.
func selectionAPI(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected mutation")
		}
		var ids []string
		var next string
		switch r.URL.Path {
		case "/v2/userCollectionTracks/me/relationships/items":
			if r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
				t.Error("missing user token")
			}
			ids = []string{"101"}
		case "/v2/playlists/p4", "/v2/playlists/repeat":
			fmt.Fprintf(w, `{"data":{"type":"playlists","id":%q}}`, strings.TrimPrefix(r.URL.Path, "/v2/playlists/"))
			return
		case "/v2/playlists/p4/relationships/items":
			if r.URL.Query().Has("page[cursor]") {
				ids = []string{"106", "107", "103"}
			} else {
				ids = []string{"104", "101", "105"}
				next = `,"links":{"next":"?page[cursor]=two"}`
			}
		case "/v2/playlists/repeat/relationships/items":
			ids = []string{"101", "101"}
		case "/v2/artists/7/relationships/albums":
			fmt.Fprint(w, `{"data":[{"type":"albums","id":"31"},{"type":"albums","id":"32"}]}`)
			return
		case "/v2/albums/31/relationships/items":
			ids = []string{"101", "105"}
		case "/v2/albums/32/relationships/items":
			ids = []string{"106"}
		case "/v2/tracks/101/relationships/similarTracks", "/v2/tracks/102/relationships/similarTracks":
			ids = []string{"101", "106"}
		case "/v2/albums/missing/relationships/items":
			if r.URL.Query().Has("page[cursor]") {
				w.WriteHeader(503)
				return
			}
			ids = []string{"106"}
			next = `,"links":{"next":"?page[cursor]=two"}`
		case "/v2/albums/many/relationships/items":
			for i := range 10 {
				ids = append(ids, fmt.Sprint(i))
			}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		details := []string{`{"type":"usageRules","id":"mx","attributes":{"countryCode":"MX","subscription":["STREAM"]}}`}
		var links []string
		seen := map[string]bool{}
		for i, id := range ids {
			meta := ""
			if strings.HasPrefix(r.URL.Path, "/v2/playlists/") {
				meta = fmt.Sprintf(`,"meta":{"itemId":"e%d"}`, i+1)
			}
			links = append(links, fmt.Sprintf(`{"type":"tracks","id":%q%s}`, id, meta))
			if seen[id] {
				continue
			}
			seen[id] = true
			bpm := map[string]string{"104": "129.9", "101": "138", "105": "130", "106": "145", "107": "145.1"}[id]
			attrs := `"explicit":false,"key":"C","keyScale":"minor","releaseDate":"2006-01-01"`
			if bpm != "" {
				attrs += `,"bpm":` + bpm
			}
			if id != "103" {
				attrs += `,"duration":"PT4M"`
			}
			if score := map[string]string{"101": "0.4", "105": "0.9", "106": "0.7"}[id]; score != "" {
				attrs += `,"popularity":` + score
			}
			details = append(details, fmt.Sprintf(`{"type":"tracks","id":%q,"attributes":{%s},"relationships":{"artists":{"data":[{"type":"artists","id":"7"}]},"usageRules":{"data":[{"type":"usageRules","id":"mx"}]}}}`, id, attrs))
		}
		fmt.Fprintf(w, `{"data":[%s],"included":[%s]%s}`, strings.Join(links, ","), strings.Join(details, ","), next)
	}
}

func TestT18SelectionSmoke(t *testing.T) {
	f := newCatalogFixture(t, selectionAPI(t))
	f.setup(t)
	args := strings.Fields("select --from playlist:p4 --bpm 130-145 --duration 16m --order bpm")
	var full, projected cli.Result
	for _, item := range []struct {
		target *cli.Result
		fields string
	}{{&full, "--json"}, {&projected, "--fields id --json"}} {
		raw, _ := f.run(t, 0, append(args, strings.Fields(item.fields)...)...)
		if json.Unmarshal([]byte(raw), item.target) != nil {
			t.Fatal(raw)
		}
	}
	if !reflect.DeepEqual(projected.Data, []cli.Row{{"id": "105"}, {"id": "101"}, {"id": "106"}}) || !reflect.DeepEqual(full.Report, projected.Report) || !reflect.DeepEqual(full.Data[0]["sources"], []any{"playlist:p4"}) {
		t.Fatal(full, projected)
	}
	report := full.Report.(map[string]any)
	sec := report["sections"].([]any)[0].(map[string]any)
	counts := sec["excluded"].(map[string]any)
	if sec["achieved"] != 720.0 || sec["gap"] != 240.0 || counts["unknownBpm"] != 1.0 || counts["outsideBpm"] != 2.0 || len(report["adjacent"].([]any)) != 2 {
		t.Fatal(report)
	}
	rt := personalFixture(t, selectionAPI(t), "collection.read")
	_, text := directoryRun(t, rt, 0, strings.Fields("select --from favorites --from playlist:p4 --from similar:101 --from similar:102 --clean --max-per-artist 2 --section warm:10m:100-115 --section workout:40m:130-145 --section cool:10m:90-105")...)
	for _, label := range []string{"warm", "workout", "cool"} {
		if !strings.Contains(text, label) {
			t.Fatal(text)
		}
	}
}

func TestT18Sources(t *testing.T) {
	rt := personalFixture(t, selectionAPI(t), "collection.read")
	r, _ := directoryRun(t, rt, 0, strings.Fields("select --from favorites --exclude album:32 --from playlist:repeat --from similar:101 --from favorites --json")...)
	if len(r.Data) != 1 || !reflect.DeepEqual(r.Data[0]["sources"], []any{"favorites", "playlist:repeat", "playlist:repeat", "similar:101", "favorites"}) {
		t.Fatal(r)
	}
	report := r.Report.(map[string]any)
	raw, _ := json.Marshal(report["selected"])
	if string(raw) != `[{"origins":[{"entryId":null,"position":1,"seed":null,"sourceIndex":1},{"entryId":"e1","position":1,"seed":null,"sourceIndex":3},{"entryId":"e2","position":2,"seed":null,"sourceIndex":3},{"entryId":null,"position":1,"seed":"101","sourceIndex":4},{"entryId":null,"position":1,"seed":null,"sourceIndex":5}],"section":1}]` {
		t.Fatal(string(raw))
	}
	for _, opt := range []string{"--from", "--exclude"} {
		r, _ = directoryRun(t, rt, 6, "select", "--from", "favorites", opt, "album:missing", "--json")
		coverage := r.Report.(map[string]any)["sources"].([]any)[1].(map[string]any)
		if r.Status != "incomplete" || len(r.Data) != 0 || coverage["complete"] != false || coverage["examined"] != 1.0 || coverage["excluded"] != (opt == "--exclude") || r.Issues[0].Input != "album:missing" {
			t.Fatal(r)
		}
	}
	rt = personalFixture(t, noService(t))
	directoryRun(t, rt, 3, "select", "--from", "playlist:p4", "--exclude", "favorites")
}

func TestT18PlansC05(t *testing.T) {
	rt := personalFixture(t, selectionAPI(t))
	for _, tc := range []struct{ args, ids string }{
		{"artist:7 --order popularity:desc --count 2", "105 106"},
		{"playlist:p4 --bpm 130-145", "101 105 106"},
		{"playlist:p4 --bpm 130-145 --count 2", "101 105"},
		{"playlist:p4 --section a:480s:130-145 --order bpm:desc", "106 101"},
		{"playlist:p4 --year 2000-2009 --key C --scale minor --max-popularity .5 --clean --exclude-artist artist:6 --exclude-artist 8 --space-artists", "101"},
		{"playlist:p4 --exclude-artist 7", ""},
		{"playlist:repeat --duplicates keep", "101 101"},
	} {
		r, _ := directoryRun(t, rt, 0, strings.Fields("select --from "+tc.args+" --fields id --json")...)
		var ids []string
		for _, row := range r.Data {
			ids = append(ids, row["id"].(string))
		}
		if strings.Join(ids, " ") != tc.ids {
			t.Fatal(r)
		}
	}
	_, text := directoryRun(t, rt, 0, "select", "--from", "playlist:p4", "--json")
	if !strings.Contains(text, `"partialDuration":true`) {
		t.Fatal(text)
	}
	_, diag := directoryRun(t, rt, 1, "select", "--from", "album:many", "--space-artists", "--json")
	if !strings.Contains(diag, "SELECTION_LIMIT") || !strings.Contains(diag, "narrower") {
		t.Fatal(diag)
	}
}

func TestT18InvalidBeforeReads(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	for _, opts := range []string{"--duration 1m --count 3", "--section s:2s:1-2 --bpm 1-2", "--section s:2s:1-2 --count 1", "--section s:2s:1-2 --duration 1m", "--section s:2s:1-2 --section s:2s:2-3", "--duration 0s", "--duration 1.5m", "--max-popularity 1.01", "--bpm 145-130"} {
		directoryRun(t, rt, 2, strings.Fields("select --from playlist:p4 "+opts)...)
	}
	directoryRun(t, rt, 2, "select", "--from", "favorites", "--section", "two words:1m:1-2")
}

func TestT18PrivateSourceGrants(t *testing.T) {
	for _, code := range []int{3, 0} {
		grants := []string{"collection.read"}
		if code == 0 {
			grants = append(grants, "playlists.read")
		}
		api := selectionAPI(t)
		rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v2/playlists/") && r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
				if r.URL.Path != "/v2/playlists/p4" {
					t.Error("wrong playlist route")
				}
				w.WriteHeader(403)
				fmt.Fprint(w, `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`)
				return
			}
			api(w, r)
		}, grants...)
		directoryRun(t, rt, code, "select", "--from", "favorites", "--exclude", "playlist:p4", "--json")
	}
}

func TestT18G11G12Sources(t *testing.T) {
	rt := personalFixture(t, selectionAPI(t), "collection.read")
	for _, tc := range []struct{ args, ids string }{
		{"--from favorites --from playlist:repeat --from playlist:p4", "101 104 105 106 107 103"},
		{"--from similar:101 --exclude favorites --exclude playlist:repeat", "106"},
		{"--from similar:101 --exclude favorites --exclude playlist:p4", ""},
	} {
		r, _ := directoryRun(t, rt, 0, strings.Fields("select "+tc.args+" --json")...)
		var ids []string
		for _, row := range r.Data {
			ids = append(ids, row["id"].(string))
		}
		if r.Kind != "track" || strings.Join(ids, " ") != tc.ids {
			t.Fatal(tc.args, r)
		}
	}
}
