package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
)

func runMix(t *testing.T, rt *runtime, exit int, args ...string) (cli.Result, string) {
	t.Helper()
	var out, diag bytes.Buffer
	got := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, append(append([]string{"mix"}, args...), "--json"))
	noDisclosure(t, out.String()+diag.String())
	if got != exit || exit != 0 && exit != 6 && out.Len() != 0 || exit == 0 && diag.Len() != 0 {
		t.Fatalf("mix %v: exit %d, %s %s", args, got, out.String(), diag.String())
	}
	var result cli.Result
	if exit == 0 || exit == 6 {
		if json.Unmarshal(out.Bytes(), &result) != nil || result.Page == nil || result.Page.Complete != (exit == 0) {
			t.Fatal(out.String())
		}
	}
	return result, diag.String()
}

func mixFixture(t *testing.T, failNext bool) *runtime {
	t.Helper()
	return personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || !slices.Contains(q["include"], "items") {
			t.Error("bad personal mix request")
			w.WriteHeader(400)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v2/user") && q.Has("countryCode") {
			t.Error("country on directory")
		}
		next := q.Get("page[cursor]") == "2"
		id := ""
		switch r.URL.Path {
		case "/v2/userDailyMixes/me/relationships/items":
			if !next {
				fmt.Fprint(w, `{"data":[{"type":"playlists","id":"d1"}],"included":[{"type":"playlists","id":"d1","attributes":{"name":"Morning"}}],"links":{"next":"?page[cursor]=2"}}`)
				return
			}
			id = "d2"
		case "/v2/userDiscoveryMixes/me/relationships/items":
			id = "discover"
		case "/v2/userNewReleaseMixes/me/relationships/items":
			id = "new"
		case "/v2/playlists/d2/relationships/items", "/v2/playlists/discover/relationships/items", "/v2/playlists/new/relationships/items":
			if q.Get("countryCode") != "MX" || !slices.Contains(q["include"], "items.albums") {
				t.Error("missing regional metadata")
			}
			if !next {
				fmt.Fprint(w, `{"data":[{"type":"tracks","id":"B"},{"type":"tracks","id":"A"}],"included":[{"type":"tracks","id":"A","relationships":{"albums":{"data":[{"type":"albums","id":"R"}]}}},{"type":"albums","id":"R","attributes":{"releaseDate":"2026-11-12"}}],"links":{"next":"?page[cursor]=2"}}`)
			} else if failNext {
				w.WriteHeader(503)
			} else {
				fmt.Fprint(w, `{"data":[{"type":"tracks","id":"B"}]}`)
			}
			return
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		fmt.Fprintf(w, `{"data":[{"type":"playlists","id":%q}],"included":[{"type":"playlists","id":%q,"attributes":{"name":%q}}]}`, id, id, "Mix "+id)
	}, "recommendations.read")
}

func TestC07MixSmoke(t *testing.T) {
	rt := mixFixture(t, false)
	list, _ := runMix(t, rt, 0, "list", "--limit", "2")
	if list.Kind != "mix" || len(list.Data) != 2 || len(list.Data[0]) != 3 || list.Data[0]["name"] != "Morning" || list.Data[1]["mixType"] != "daily" || list.Page.Next == nil {
		t.Fatal(list)
	}
	rest, _ := runMix(t, rt, 0, "list", "--limit", "2", "--cursor", *list.Page.Next)
	if len(rest.Data) != 2 || rest.Data[0]["mixType"] != "discovery" || rest.Data[1]["mixType"] != "new-release" || rest.Page.Next != nil {
		t.Fatal(rest)
	}
	id := list.Data[1]["id"].(string)
	tracks, _ := runMix(t, rt, 0, "tracks", id, "--limit", "2")
	if tracks.Kind != "track" || len(tracks.Data) != 2 || tracks.Data[0]["id"] != "B" || tracks.Data[1]["id"] != "A" || tracks.Data[1]["mixId"] != id || tracks.Page.Next == nil {
		t.Fatal(tracks)
	}
	more, _ := runMix(t, rt, 0, "tracks", id, "--limit", "2", "--cursor", *tracks.Page.Next)
	if len(more.Data) != 1 || more.Data[0]["id"] != "B" || more.Data[0]["mixId"] != id || more.Page.Next != nil {
		t.Fatal(more)
	}
}

func TestC08C09MixKinds(t *testing.T) {
	rt := mixFixture(t, false)
	for kind, id := range map[string]string{"discovery": "discover", "new-release": "new"} {
		tracks, _ := runMix(t, rt, 0, "tracks", kind, "--all", "--fields", "id,releaseDate,mixId")
		if len(tracks.Data) != 3 || len(tracks.Data[0]) != 3 || tracks.Data[0]["releaseDate"] != nil || tracks.Data[1]["releaseDate"] != "2026-11-12" || tracks.Data[2]["mixId"] != id {
			t.Fatal(tracks)
		}
	}
	_, msg := runMix(t, rt, 4, "tracks", "daily")
	if !strings.Contains(msg, "Choose an ID") {
		t.Fatal(msg)
	}
	runMix(t, rt, 4, "tracks", "unrelated")
}

func TestC07MixDenied(t *testing.T) {
	rt := personalFixture(t, noService(t), "playlists.read")
	runMix(t, rt, 3, "list")
	runMix(t, rt, 3, "tracks", "daily")
	expired := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/userDiscoveryMixes/me/relationships/items" {
			t.Errorf("unexpected fallback %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}, "recommendations.read")
	runMix(t, expired, 3, "tracks", "discovery")
}

func TestC09MixFailedContinuation(t *testing.T) {
	tracks, _ := runMix(t, mixFixture(t, true), 6, "tracks", "new-release", "--all")
	if tracks.Status != "incomplete" || len(tracks.Data) != 2 || len(tracks.Issues) != 1 || tracks.Data[1]["mixId"] != "new" {
		t.Fatal(tracks)
	}
}
