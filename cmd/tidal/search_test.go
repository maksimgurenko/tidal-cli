package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/cli"
)

// catalogFixture shares a synthetic app registration across CLI processes.
// The supplied handler sees only authenticated catalog requests.
type catalogFixture struct {
	profile string
	server  *httptest.Server
	now     time.Time
}

func newCatalogFixture(t *testing.T, h http.HandlerFunc) catalogFixture {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/oauth2/token" {
			id, secret, ok := r.BasicAuth()
			if !ok || id != "demo" || secret != fakeAppSecret || r.Method != "POST" || r.PostFormValue("grant_type") != "client_credentials" {
				t.Error("wrong catalog credential route")
				w.WriteHeader(401)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":60}`, fakeAppToken)
			return
		}
		q := r.URL.Query()
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+fakeAppToken || q.Get("countryCode") != "MX" || q.Has("filter[bpm]") || q.Has("replaceMedia") {
			t.Error("wrong catalog request")
			w.WriteHeader(400)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return catalogFixture{t.TempDir(), srv, time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
}

func (f catalogFixture) setup(t *testing.T) {
	t.Helper()
	master, slave := terminals(t)
	cmd := fixtureCommand(t, f.profile, f.server, f.now, strings.Fields(setupArgs)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	prompt := readTerminal(t, master)
	if !strings.Contains(prompt, "Client secret (hidden)") {
		t.Fatal("missing setup prompt")
	}
	if _, err := io.WriteString(master, fakeAppSecret+"\n"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	out := readTerminal(t, master)
	if !strings.Contains(out, "Catalog configured · MX") || strings.Contains(prompt+out, fakeAppSecret) {
		t.Fatal("wrong setup result or credential exposed")
	}
}

func (f catalogFixture) run(t *testing.T, exit int, args ...string) (string, string) {
	t.Helper()
	cmd := fixtureCommand(t, f.profile, f.server, f.now, args...)
	var diag bytes.Buffer
	cmd.Stderr = &diag
	b, err := cmd.Output()
	var e *exec.ExitError
	if exit == 0 && err != nil || exit != 0 && (!errors.As(err, &e) || e.ExitCode() != exit) {
		t.Fatalf("expected exit %d, got %v (%s)", exit, err, diag.String())
	}
	out := string(b)
	for _, secret := range []string{fakeAppSecret, fakeAppToken} {
		if strings.Contains(out+diag.String(), secret) {
			t.Fatal("credential exposed")
		}
	}
	if exit == 0 && diag.Len() > 0 || exit != 0 && !strings.Contains(diag.String(), "error[") || exit != 0 && exit != 6 && out != "" {
		t.Fatalf("unexpected streams %q %q", out, diag.String())
	}
	return out, diag.String()
}

func (f catalogFixture) page(t *testing.T, kind string, args ...string) cli.Result {
	t.Helper()
	out, _ := f.run(t, 0, append(args, "--json")...)
	var result cli.Result
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Kind != kind || result.Status != "ok" || result.Page == nil || !result.Page.Complete || result.Data == nil {
		t.Fatalf("invalid result %s", out)
	}
	return result
}

const runTracks = `{"data":[{"type":"searchResults","id":"q","relationships":{"tracks":{"data":[{"type":"tracks","id":"101"},{"type":"tracks","id":"102"}]}}}],
 "included":[
 {"type":"albums","id":"32","attributes":{"title":"Night Hall"}},
 {"type":"tracks","id":"102","attributes":{"title":"Run","version":"Live","duration":"PT4M","bpm":138},"relationships":{"artists":{"data":[{"type":"artists","id":"7"}]},"albums":{"data":[{"type":"albums","id":"32"}]}}},
 {"type":"artists","id":"7","attributes":{"name":"Ida Vale"}},
 {"type":"albums","id":"31","attributes":{"title":"Daylight"}},
 {"type":"tracks","id":"101","attributes":{"title":"Run","version":"Original","duration":"PT240S","bpm":138},"relationships":{"artists":{"data":[{"type":"artists","id":"7"}]},"albums":{"data":[{"type":"albums","id":"31"}]}}}
 ]}`

func TestK13A01A08FirstSearchSmoke(t *testing.T) {
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/v2/searchResults" || q.Get("filter[query]") != "Run" || !reflect.DeepEqual(q["include"], []string{"tracks", "tracks.artists", "tracks.albums", "tracks.usageRules"}) {
			t.Error("wrong track query")
		}
		io.WriteString(w, runTracks)
	})
	_, diag := f.run(t, 3, "search", "track", "Run")
	if !strings.Contains(diag, "tidal auth setup --help") {
		t.Fatal(diag)
	}
	f.setup(t)
	out, _ := f.run(t, 0, "search", "track", "Run", "--artist", "Ida Vale")
	for _, s := range []string{"101", "102", "Ida Vale", "Daylight", "Night Hall", "Original", "Live", "4:00"} {
		if !strings.Contains(out, s) {
			t.Fatal(out)
		}
	}
	args := strings.Fields("search track Run --limit 1 --fields id,title,artists,bpm")
	first := f.page(t, "track", args...)
	if first.Page.Next == nil {
		t.Fatal(first)
	}
	second := f.page(t, "track", append(args, "--cursor", *first.Page.Next)...)
	want := []cli.Row{}
	for _, id := range []string{"101", "102"} {
		want = append(want, cli.Row{"id": id, "title": "Run", "artists": []any{"Ida Vale"}, "bpm": float64(138)})
	}
	if second.Page.Next != nil || len(first.Data) != 1 || !reflect.DeepEqual(append(first.Data, second.Data...), want) {
		t.Fatal(first, second)
	}
	f.run(t, 2, "search", "track", "Run", "--cursor", *first.Page.Next)
}

func TestA03A04A05A06B03Catalog(t *testing.T) {
	const artists = `{"type":"artists","id":"7","attributes":{"name":"Ida Vale","externalLinks":[{"href":"https://tidal.com/artist/7","meta":{"type":"TIDAL_SHARING"}}]}},
 {"type":"artists","id":"8","attributes":{"name":"Ida Vale","externalLinks":[{"href":"https://tidal.com/artist/8","meta":{"type":"TIDAL_SHARING"}}]}}`
	const credits = `"relationships":{"artists":{"data":[{"type":"artists","id":"7"}]}}`
	const albums = `{"type":"albums","id":"31","attributes":{"title":"Daylight","version":"Standard","releaseDate":"2024-06-14"},` + credits + `},
 {"type":"albums","id":"32","attributes":{"title":"Daylight","version":"Deluxe","releaseDate":"2025-01-01"},` + credits + `}`
	const playlists = `{"type":"playlists","id":"p","attributes":{"name":"Gym","playlistType":"USER","numberOfItems":3,"numberOfTrackItems":2},"relationships":{"owners":{"data":[{"type":"users","id":"u"}]}}},
 {"type":"users","id":"u","attributes":{"username":"Coach"}},
 {"type":"playlists","id":"e","attributes":{"name":"Techno","playlistType":"EDITORIAL","numberOfItems":0}}`
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		rel := q.Get("include")
		switch r.URL.Path {
		case "/v2/searchSuggestions":
			if rel != "directHits" || q.Get("filter[query]") != "Id" {
				t.Error("wrong suggestions request")
			}
			fmt.Fprintf(w, `{"data":[{"type":"searchSuggestions","id":"s","attributes":{"suggestions":[{"query":"Ida"}]},"relationships":{"directHits":{"data":[{"type":"artists","id":"7"},{"type":"albums","id":"31"}]}}}],"included":[%s,%s]}`, artists, albums)
		case "/v2/tracks":
			if q.Get("filter[isrc]") != "USABC2400001" || q.Has("filter[query]") {
				t.Error("wrong ISRC request")
			}
			fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"101","attributes":{"isrc":"USABC2400001"},"relationships":{"albums":{"data":[{"type":"albums","id":"31"}]}}},
   {"type":"tracks","id":"109","attributes":{"isrc":"USABC2400001"},"relationships":{"albums":{"data":[{"type":"albums","id":"32"}]}}}],"included":[%s]}`, albums)
		case "/v2/searchResults":
			var a, b, details string
			switch q.Get("filter[query]") {
			case "Ida Vale":
				a, b, details = "8", "7", artists
			case "Daylight":
				a, b, details = "31", "32", artists+","+albums
			case "gym techno":
				a, b, details = "e", "p", playlists
			default:
				t.Error("wrong search query")
			}
			fmt.Fprintf(w, `{"data":[{"type":"searchResults","id":"q","relationships":{%q:{"data":[{"type":%q,"id":%q},{"type":%q,"id":%q}]}}}],"included":[%s]}`, rel, rel, a, rel, b, details)
		default:
			t.Error("unexpected path")
		}
	})
	f.setup(t)
	for _, tc := range []struct {
		kind string
		args []string
		want string
	}{
		{"artist", []string{"search", "artist", "Ida Vale", "--fields", "id,name,link"}, `[{"id":"8","name":"Ida Vale","link":"https://tidal.com/artist/8"},{"id":"7","name":"Ida Vale","link":"https://tidal.com/artist/7"}]`},
		{"album", []string{"search", "album", "Daylight", "--fields", "id,artists,edition,releaseDate"}, `[{"id":"31","artists":["Ida Vale"],"edition":"Standard","releaseDate":"2024-06-14"},{"id":"32","artists":["Ida Vale"],"edition":"Deluxe","releaseDate":"2025-01-01"}]`},
		{"playlist", []string{"search", "playlist", "gym techno", "--fields", "id,playlistType,entryCount,trackCount,owner,ownerId"}, `[{"id":"e","playlistType":"EDITORIAL","entryCount":0,"trackCount":null,"owner":null,"ownerId":null},{"id":"p","playlistType":"USER","entryCount":3,"trackCount":2,"owner":"Coach","ownerId":"u"}]`},
		{"suggestion", []string{"suggest", "Id"}, `[{"text":"Ida","ref":null},{"text":"Ida Vale","ref":"artist:7"},{"text":"Daylight","ref":"album:31"}]`},
		{"track", []string{"search", "track", "--isrc", "USABC2400001", "--fields", "id,albumId,isrc,bpm"}, `[{"id":"101","albumId":"31","isrc":"USABC2400001","bpm":null},{"id":"109","albumId":"32","isrc":"USABC2400001","bpm":null}]`},
	} {
		got := f.page(t, tc.kind, tc.args...)
		var want []cli.Row
		if json.Unmarshal([]byte(tc.want), &want) != nil || !reflect.DeepEqual(got.Data, want) || got.Page.Next != nil {
			t.Errorf("%s got %#v", tc.kind, got.Data)
		}
	}
}

func TestK11SearchErrors(t *testing.T) {
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("filter[query]") {
		case "empty":
			io.WriteString(w, `{"data":[]}`)
			return
		case "denied":
			w.WriteHeader(403)
		case "broken":
			w.WriteHeader(503)
		case "partial":
			io.WriteString(w, `{"data":[{"type":"searchResults","id":"q","relationships":{"tracks":{"data":[{"type":"tracks","id":"1"}],"links":{"next":"?page[cursor]=2"}}}}]}`)
			return
		default:
			w.Header().Set("Retry-After", "42")
			w.WriteHeader(429)
		}
		io.WriteString(w, fakeAppSecret)
	})
	f.setup(t)
	if rows := f.page(t, "track", "search", "track", "empty"); len(rows.Data) != 0 || rows.Page.Next != nil {
		t.Fatal(rows)
	}
	f.run(t, 3, "search", "track", "denied")
	f.run(t, 1, "search", "track", "broken")
	for _, test := range []struct {
		text string
		code int
	}{{"limited", 1}, {"partial", 6}} {
		out, diag := f.run(t, test.code, "search", "track", test.text, "--all", "--json")
		if !strings.Contains(diag, "42 seconds") || !strings.Contains(diag, "manual retry") {
			t.Fatal(diag)
		}
		if test.code == 6 {
			var res cli.Result
			if json.Unmarshal([]byte(out), &res) != nil || res.Status != "incomplete" || len(res.Data) != 1 || len(res.Issues) != 1 || res.Issues[0].Input != "partial" || res.Page == nil || res.Page.Complete || res.Page.Next == nil {
				t.Fatal(out)
			}
		}
	}
}
