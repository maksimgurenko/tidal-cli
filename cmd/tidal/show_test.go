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

const drift = `{"data":{"type":"tracks","id":"103","attributes":{"title":"Drift","popularity":0,"explicit":false},"relationships":{"artists":{"data":[{"type":"artists","id":"7"}]}}},"included":[{"type":"artists","id":"7","attributes":{"name":"Sola"}}]}`

func showFixture(t *testing.T) catalogFixture {
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("filter[query]") || q.Has("share") {
			t.Error(r.URL)
		}
		switch r.URL.Path {
		case "/v2/tracks/103":
			if !slices.Equal(q["include"], []string{"artists", "albums", "usageRules"}) {
				t.Error(r.URL)
			}
			fmt.Fprint(w, drift)
		case "/v2/tracks/101":
			fmt.Fprint(w, `{"data":{"type":"tracks","id":"101","attributes":{"title":"Run","duration":"PT4M","bpm":138,"version":"Original","key":"C","keyScale":"minor","mediaTags":["Lossless"],"toneTags":["happy"],"externalLinks":[{"href":"https://tidal.com/track/101","meta":{"type":"TIDAL_SHARING"}}]},"relationships":{"albums":{"data":[{"type":"albums","id":"31"}]}}},"included":[{"type":"albums","id":"31","attributes":{"title":"Daylight","releaseDate":"2024-06-14"}}]}`)
		case "/v2/artists/7":
			fmt.Fprint(w, `{"data":{"type":"artists","id":"7","attributes":{"name":"Sola"}}}`)
		case "/v2/albums/31":
			fmt.Fprint(w, `{"data":{"type":"albums","id":"31","attributes":{"title":"Daylight"}}}`)
		case "/v2/playlists/p7":
			fmt.Fprint(w, playlistMeta)
		case "/v2/tracks/gone":
			w.WriteHeader(404)
		case "/v2/tracks/limited":
			w.Header().Set("Retry-After", "31")
			w.WriteHeader(429)
		default:
			t.Error(r.URL)
		}
	})
	f.setup(t)
	return f
}

func showResult(t *testing.T, out, kind string, n int) cli.Result {
	t.Helper()
	var got cli.Result
	if json.Unmarshal([]byte(out), &got) != nil || got.Kind != kind || len(got.Data) != n || got.Page != nil {
		t.Fatal(out)
	}
	return got
}

func TestA07ShowLinks(t *testing.T) {
	f := showFixture(t)
	for kind, id := range map[string]string{"track": "103", "artist": "7", "album": "31", "playlist": "p7"} {
		args := []string{"show", "--json", kind + ":" + id}
		for _, host := range []string{"tidal.com", "listen.tidal.com"} {
			for _, prefix := range []string{"/", "/browse/"} {
				args = append(args, "https://"+host+prefix+kind+"/"+id+"?share=test#fragment")
			}
		}
		out, _ := f.run(t, 0, args...)
		rows := showResult(t, out, kind, 5).Data
		for i, row := range rows {
			if row["id"] != id || row["resolved"] != true || row["input"] != args[i+2] || row["reason"] != nil {
				t.Fatal(out)
			}
			if kind == "playlist" && row["entriesCommand"] != "tidal playlist entries playlist:p7" {
				t.Fatal(out)
			}
			delete(row, "input")
			if !reflect.DeepEqual(row, rows[0]) {
				t.Fatal(out)
			}
		}
	}
}

func TestB01B04B05ShowSmoke(t *testing.T) {
	f := showFixture(t)
	args := strings.Fields("show https://tidal.com/track/103 --fields id,title,artists,bpm")
	out, _ := f.run(t, 0, args...)
	if strings.Join(strings.Fields(out), " ") != `ID TITLE ARTISTS BPM "103" "Drift" "Sola" unknown` {
		t.Fatal(out)
	}
	out, _ = f.run(t, 0, append(args, "--json")...)
	if !reflect.DeepEqual(showResult(t, out, "track", 1).Data[0], cli.Row{"id": "103", "title": "Drift", "artists": []any{"Sola"}, "bpm": nil}) {
		t.Fatal(out)
	}
	out, _ = f.run(t, 6, "show", "track:101", "track:gone", "track:103", "track:101", "--json")
	got := showResult(t, out, "track", 4)
	a, b, c := got.Data[0], got.Data[1], got.Data[2]
	if got.Status != "incomplete" || len(got.Issues) != 1 || got.Issues[0].Input != "track:gone" || !reflect.DeepEqual(a, got.Data[3]) || b["input"] != "track:gone" || b["resolved"] != false || b["id"] != nil || b["reason"] == nil || len(b) != len(a) || c["popularity"] != float64(0) || c["explicit"] != false || c["bpm"] != nil {
		t.Fatal(out)
	}
	for k, v := range (cli.Row{"id": "101", "album": "Daylight", "albumId": "31", "version": "Original", "duration": float64(240), "releaseDate": "2024-06-14", "key": "C", "scale": "minor", "bpm": float64(138), "quality": []any{"Lossless"}, "moods": []any{"happy"}, "region": "MX", "link": "https://tidal.com/track/101"}) {
		if !reflect.DeepEqual(a[k], v) {
			t.Fatal(k, out)
		}
	}
	out, _ = f.run(t, 6, "show", "track:103", "playlist:p7", "track:gone", "--fields", "input,resolved,id", "--json")
	if got := showResult(t, out, "resource", 3); len(got.Data[0]) != 3 || got.Data[1]["id"] != "p7" || got.Data[2]["resolved"] != false {
		t.Fatal(out)
	}
	f.run(t, 4, "show", "track:gone", "--json")
	out, diag := f.run(t, 6, "show", "track:103", "track:limited", "track:never", "--json")
	if len(showResult(t, out, "track", 3).Issues) != 2 || !strings.Contains(diag, "31 seconds") {
		t.Fatal(out, diag)
	}
}

func TestA07ShowRoutes(t *testing.T) {
	for _, tc := range []struct {
		args       string
		grant      bool
		exit, user int
	}{
		{"playlist:p7 playlist:p9", true, 0, 1},
		{"playlist:p7 playlist:p9", false, 6, 0},
		{"playlist:p9", false, 3, 0},
		{"https://tidal.com/playlist/p9", true, 3, 0},
		{"https://tidal.com/playlist/p7 track:103 playlist:p9 track:103", true, 0, 1},
		{"https://tidal.com/playlist/p7 track:103 playlist:p9 track:103", false, 6, 0},
		{"playlist:bad", true, 1, 0},
	} {
		t.Run(tc.args, func(t *testing.T) {
			var user atomic.Int32
			var grants []string
			if tc.grant {
				grants = []string{"playlists.read"}
			}
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Query().Get("countryCode") != "MX" {
					t.Error(r.URL)
				}
				if r.Header.Get("Authorization") == "Bearer "+fixtureUserToken {
					user.Add(1)
					if r.URL.Path != "/v2/playlists/p9" {
						t.Error(r.URL)
					}
					fmt.Fprint(w, strings.ReplaceAll(playlistMeta, "p7", "p9"))
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+fakeAppToken {
					t.Error("expected app")
				}
				switch r.URL.Path {
				case "/v2/playlists/p7":
					fmt.Fprint(w, playlistMeta)
				case "/v2/tracks/103":
					fmt.Fprint(w, drift)
				case "/v2/playlists/p9":
					w.WriteHeader(403)
					fmt.Fprint(w, `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`)
				case "/v2/playlists/bad":
					w.WriteHeader(503)
				default:
					t.Error(r.URL)
				}
			}, grants...)
			var out, diag bytes.Buffer
			args := strings.Fields(tc.args)
			code := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, append([]string{"show", "--json"}, args...))
			if code != tc.exit || int(user.Load()) != tc.user || (code == 0) != (diag.Len() == 0) {
				t.Fatal(code, user.Load(), diag.String())
			}
			if code != 0 && code != 6 {
				if out.Len() != 0 {
					t.Fatal(out.String())
				}
				return
			}
			kind := "playlist"
			if len(args) == 4 {
				kind = "resource"
			}
			got := showResult(t, out.String(), kind, len(args))
			for i, row := range got.Data {
				if row["input"] != args[i] || row["resolved"] != (tc.grant || args[i] != "playlist:p9") {
					t.Fatal(out.String())
				}
			}
		})
	}
}

func TestB06ShowAlternatives(t *testing.T) {
	const code = "USABC2400001"
	track := func(id, isrc, rule string) string {
		return fmt.Sprintf(`{"type":"tracks","id":%q,"attributes":{"isrc":%q},"relationships":{"usageRules":{"data":{"type":"usageRules","id":%q}}}}`, id, isrc, rule)
	}
	const rules = `"included":[{"type":"usageRules","id":"yes","attributes":{"countryCode":"MX","subscription":["STREAM"]}},{"type":"usageRules","id":"no","attributes":{"countryCode":"MX","subscription":[]}}]`
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/tracks/original", "/v2/tracks/none", "/v2/tracks/fail":
			id := strings.TrimPrefix(r.URL.Path, "/v2/tracks/")
			isrc := map[string]string{"original": code, "none": "USABC2400002", "fail": "USABC2400003"}[id]
			fmt.Fprintf(w, `{"data":%s,%s}`, track(id, isrc, "no"), rules)
		case "/v2/tracks":
			q := r.URL.Query()
			if q.Has("filter[query]") || !slices.Contains(q["include"], "usageRules") {
				t.Error(r.URL)
			}
			switch q.Get("filter[isrc]") {
			case code:
				if q.Get("page[cursor]") == "next" {
					fmt.Fprintf(w, `{"data":[%s,%s,%s],%s}`, track("z", code, "yes"), track("a", code, "yes"), track("unknown", code, "missing"), rules)
				} else {
					fmt.Fprintf(w, `{"data":[%s,%s,%s,%s],%s,"links":{"next":"?page[cursor]=next"}}`, track("original", code, "yes"), track("z", code, "yes"), track("other", "USABC2400009", "yes"), track("restricted", code, "no"), rules)
				}
			case "USABC2400002":
				fmt.Fprint(w, `{"data":[]}`)
			case "USABC2400003":
				if q.Has("page[cursor]") {
					w.WriteHeader(503)
					return
				}
				fmt.Fprintf(w, `{"data":[%s],%s,"links":{"next":"?page[cursor]=fail"}}`, track("partial", "USABC2400003", "yes"), rules)
			default:
				t.Error(r.URL)
			}
		default:
			t.Error(r.URL)
		}
	})
	f.setup(t)
	out, _ := f.run(t, 6, "show", "track:original", "track:none", "track:fail", "--json")
	got := showResult(t, out, "track", 3)
	a, b, c := got.Data[0], got.Data[1], got.Data[2]
	if a["id"] != "original" || a["availability"] != "unavailable" || !reflect.DeepEqual(a["alternatives"], []any{"z", "a"}) || !reflect.DeepEqual(b["alternatives"], []any{}) || c["alternatives"] != nil || c["resolved"] != true || c["reason"] == nil || len(got.Issues) != 1 || got.Issues[0].Input != "track:fail" {
		t.Fatal(out)
	}
	out, _ = f.run(t, 0, "show", "track:original")
	if !strings.Contains(out, `["z","a"]`) || !strings.Contains(out, "unavailable") {
		t.Fatal(out)
	}
}

func TestB06ShowMissingEvidence(t *testing.T) {
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/tracks/1" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"data":{"type":"tracks","id":"1","relationships":{"usageRules":{"data":{"type":"usageRules","id":"no"}}}},"included":[{"type":"usageRules","id":"no","attributes":{"countryCode":"MX","subscription":[]}}]}`)
	})
	f.setup(t)
	cmd := fixtureCommand(t, f.profile, f.server, f.now, "show", "track:1", "--json")
	var diag bytes.Buffer
	cmd.Stderr = &diag
	out, err := cmd.Output()
	if err != nil || !strings.Contains(diag.String(), "No ISRC") {
		t.Fatal(err, diag.String())
	}
	row := showResult(t, string(out), "track", 1).Data[0]
	if row["alternatives"] != nil || row["reason"] == nil || row["resolved"] != true {
		t.Fatal(string(out))
	}
}
