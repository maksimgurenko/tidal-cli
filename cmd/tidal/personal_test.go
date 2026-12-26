package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/store"
)

func directoryFixture(t *testing.T, broken string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		token := fixtureUserToken
		if r.URL.Path == "/v2/playlists/p9/relationships/items" {
			token = fakeAppToken
		}
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("wrong method or credentials", r.URL)
		}
		if strings.HasPrefix(r.URL.Path, "/v2/userCollection") {
			if q.Has("countryCode") {
				t.Error("unsupported country parameter")
			}
		} else if q.Get("countryCode") != "MX" {
			t.Error("missing account country")
		}
		next := q.Get("page[cursor]") == "two"
		switch r.URL.Path {
		case "/v2/playlists":
			if q.Get("filter[owners.id]") != "me" || q.Get("include") != "owners" {
				t.Error(r.URL)
			}
			if next {
				fmt.Fprint(w, `{"data":[{"type":"playlists","id":"p8","attributes":{"name":"Morning Gym"}}]}`)
			} else {
				fmt.Fprint(w, `{"data":[{"type":"playlists","id":"p7","attributes":{"name":"Gym","numberOfItems":4,"numberOfTrackItems":3,"duration":"PT2M","accessType":"PUBLIC"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}],"included":[{"type":"users","id":"u1","attributes":{"username":"Max"}}],"links":{"next":"?page[cursor]=two"}}`)
			}
		case "/v2/userCollectionPlaylists/me/relationships/items":
			if q.Get("collectionView") != "FLAT" {
				t.Error(r.URL)
			}
			if broken == "saved rate" {
				w.Header().Set("Retry-After", "37")
				w.WriteHeader(429)
				return
			}
			if broken == "denied" {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `{"data":[{"type":"playlists","id":"p7"},{"type":"playlists","id":"p9"}],"included":[
 {"type":"playlists","id":"p7","relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}},
 {"type":"playlists","id":"p9","attributes":{"name":"GYM","numberOfItems":28},"relationships":{"owners":{"data":[{"type":"users","id":"u2"}]}}},
 {"type":"users","id":"u2","attributes":{"username":"Ren"}}]}`)
		case "/v2/playlists/p7/relationships/items":
			if broken == "rate" {
				w.Header().Set("Retry-After", "7")
				w.WriteHeader(429)
				return
			}
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"a"}},{"type":"videos","id":"101"},{"type":"tracks","id":"101","meta":{"itemId":"b"}}]}`)
		case "/v2/playlists/p8/relationships/items":
			if broken == "rate" {
				t.Error("did not stop")
			}
			if broken == "missing" {
				w.WriteHeader(404)
				return
			}
			fmt.Fprint(w, `{"data":[]}`)
		case "/v2/playlists/p9/relationships/items":
			if broken == "rate" {
				t.Error("did not stop")
			}
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"c"}}]}`)
		case "/v2/userCollectionTracks/me/relationships/items":
			if next {
				if broken == "track" {
					w.WriteHeader(503)
					return
				}
				fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101"}],"included":[{"type":"tracks","id":"101","attributes":{"title":"Studio"}}]}`)
			} else {
				fmt.Fprint(w, `{"data":[{"type":"tracks","id":"103"}],"links":{"next":"?page[cursor]=two"}}`)
			}
		case "/v2/userCollectionAlbums/me/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"albums","id":"102"}]}`)
		case "/v2/userCollectionArtists/me/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"artists","id":"7"}]}`)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}
}

func directoryRun(t *testing.T, rt *runtime, exit int, args ...string) (cli.Result, string) {
	t.Helper()
	var out, diag bytes.Buffer
	got := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, args)
	noDisclosure(t, out.String()+diag.String())
	t.Log(args, out.String(), diag.String())
	if got != exit || exit != 0 && exit != 6 && out.Len() != 0 || exit == 0 && diag.Len() != 0 {
		t.Fatalf("exit %d", got)
	}
	var result cli.Result
	if (exit == 0 || exit == 6) && args[len(args)-1] == "--json" {
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result, out.String() + diag.String()
}

func TestD01D03F06F07K02PersonalSmoke(t *testing.T) {
	rt := personalFixture(t, directoryFixture(t, ""), "playlists.read", "collection.read")
	_, owned := directoryRun(t, rt, 0, "playlist", "list", "--scope", "owned", "--name", "Gym")
	for _, value := range []string{"Gym", "Morning Gym", "p7", "Max", "PUBLIC", "2:00"} {
		if !strings.Contains(owned, value) {
			t.Error(value)
		}
	}
	_, hits := directoryRun(t, rt, 0, "playlist", "find", "101")
	if strings.Count(hits, "p7") != 2 || strings.Count(hits, "p9") != 1 {
		t.Fatal(hits)
	}
	checks, _ := directoryRun(t, rt, 0, "collection", "check", "track:101", "track:102", "--json")
	if checks.Kind != "membership" || checks.Page != nil || len(checks.Data) != 2 || checks.Data[0]["saved"] != true || checks.Data[1]["saved"] != false {
		t.Fatal(checks)
	}
}

func TestD02D03D07PersonalNames(t *testing.T) {
	rt := personalFixture(t, directoryFixture(t, ""), "playlists.read", "collection.read")
	page, _ := directoryRun(t, rt, 0, "playlist", "list", "--limit", "2", "--name", "gYm", "--json")
	if len(page.Data) != 2 || page.Page.Next == nil || page.Data[0]["duration"] != 120.0 || page.Data[0]["trackCount"] != 3.0 {
		t.Fatal(page)
	}
	rest, _ := directoryRun(t, rt, 0, "playlist", "list", "--limit", "2", "--name", "gYm", "--cursor", *page.Page.Next, "--json")
	if len(rest.Data) != 1 || rest.Data[0]["id"] != "p9" || rest.Page.Next != nil {
		t.Fatal(rest)
	}
	_, diag := directoryRun(t, rt, 4, "playlist", "entries", "name:gym", "--json")
	for _, value := range []string{"AMBIGUOUS", "Max", "Ren", "p7", "p9", "4 entries", "28 entries", "Rerun with an ID"} {
		if !strings.Contains(diag, value) {
			t.Error(value)
		}
	}
	if strings.Contains(diag, "p8") {
		t.Error(diag)
	}
	directoryRun(t, rt, 4, "playlist", "entries", "name:morning", "--json")
	directoryRun(t, rt, 0, "playlist", "entries", "name:morning gym", "--json")
}

func TestD02D07PersonalAccess(t *testing.T) {
	rt := personalFixture(t, directoryFixture(t, ""), "collection.read")
	saved, _ := directoryRun(t, rt, 0, "playlist", "list", "--scope", "saved", "--json")
	if len(saved.Data) != 1 || saved.Data[0]["id"] != "p9" {
		t.Fatal(saved)
	}
	directoryRun(t, rt, 3, "playlist", "list")
	rt = personalFixture(t, directoryFixture(t, ""), "playlists.read")
	directoryRun(t, rt, 0, "playlist", "list", "--scope", "owned")
	directoryRun(t, rt, 3, "playlist", "entries", "name:Gym")
	rt = personalFixture(t, directoryFixture(t, "denied"), "playlists.read", "collection.read")
	directoryRun(t, rt, 3, "playlist", "entries", "name:Gym")
}

func TestF01F02F06AllKinds(t *testing.T) {
	rt := personalFixture(t, directoryFixture(t, ""), "collection.read")
	for _, kind := range []string{"track", "artist", "album", "playlist"} {
		result, _ := directoryRun(t, rt, 0, "collection", "list", kind, "--all", "--json")
		if result.Kind != kind || !result.Page.Complete || len(result.Data) == 0 {
			t.Fatal(result)
		}
		for _, row := range result.Data {
			if row["type"] != kind {
				t.Fatal(row)
			}
		}
		if kind == "track" && (len(result.Data) != 2 || result.Data[1]["title"] != "Studio") {
			t.Fatal(result)
		}
	}
	args := []string{"track:102", "album:102", "track:101", "track:102", "https://tidal.com/playlist/p9", "artist:7"}
	checks, _ := directoryRun(t, rt, 0, append(append([]string{"collection", "check"}, args...), "--json")...)
	if len(checks.Data) != len(args) {
		t.Fatal(checks)
	}
	for i, r := range checks.Data {
		if r["input"] != args[i] || r["saved"] != (args[i] != "track:102") {
			t.Fatal(r)
		}
	}
	rt = personalFixture(t, directoryFixture(t, "track"), "collection.read")
	directoryRun(t, rt, 6, "collection", "list", "track", "--all", "--json")
	directoryRun(t, rt, 1, "collection", "check", "track:101", "--json")
}

func TestF07PartialScan(t *testing.T) {
	rt := personalFixture(t, directoryFixture(t, "missing"), "playlists.read", "collection.read")
	result, _ := directoryRun(t, rt, 6, "playlist", "find", "101", "--json")
	if result.Page != nil || len(result.Data) != 3 || len(result.Issues) != 1 || result.Issues[0].Input != "playlist:p8" || !strings.Contains(result.Issues[0].Reason, "Morning Gym") {
		t.Fatal(result)
	}
	for i, r := range result.Data {
		if r["position"] != []float64{1, 3, 1}[i] || r["entryId"] != []string{"a", "b", "c"}[i] {
			t.Fatal(r)
		}
	}
	rt = personalFixture(t, directoryFixture(t, "rate"), "playlists.read", "collection.read")
	_, diag := directoryRun(t, rt, 6, "playlist", "find", "101", "--json")
	if !strings.Contains(diag, "7 seconds") {
		t.Fatal(diag)
	}
}

type profileProbe struct {
	t     *testing.T
	wrote bool
}

func (w *profileProbe) Write(b []byte) (int, error) {
	p, err := store.Open(w.t.Context())
	if err != nil {
		w.t.Errorf("profile unavailable during output: %v", err)
		return 0, err
	}
	w.wrote = true
	return len(b), p.Close()
}

func TestK08K16UnlockBeforePersonalOutput(t *testing.T) {
	for _, command := range []string{"playlist list", "playlist find 101", "playlist entries", "collection list track", "collection check track:101", "mix list", "mix tracks d2"} {
		t.Run(command, func(t *testing.T) {
			var rt *runtime
			if strings.HasPrefix(command, "mix ") {
				rt = mixFixture(t, false)
			} else {
				rt = personalFixture(t, directoryFixture(t, ""), "collection.read", "playlists.read")
			}
			out := &profileProbe{t: t}
			var diag bytes.Buffer
			args := strings.Fields(command)
			if args[1] == "entries" {
				args = append(args, "name:Morning Gym")
			}
			args = append(args, "--json")
			if got := run(t.Context(), rt, cli.Streams{Out: out, Err: &diag}, args); got != 0 || !out.wrote {
				t.Fatalf("exit %d %s", got, diag.String())
			}
		})
	}
}

func TestIncompleteDirectorySlice(t *testing.T) {
	rt := personalFixture(t, directoryFixture(t, "saved rate"), "playlists.read", "collection.read")
	page, output := directoryRun(t, rt, 6, "playlist", "list", "--limit", "1", "--json")
	if page.Status != "incomplete" || len(page.Data) != 1 || page.Data[0]["id"] != "p7" || len(page.Issues) != 1 || page.Page.Next != nil || page.Page.Complete || !strings.Contains(output, "error[RATE_LIMIT]") || !strings.Contains(output, "37 seconds before a manual retry") {
		t.Fatal(output)
	}
}
