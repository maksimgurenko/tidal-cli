package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/store"
)

func TestT19G15Smoke(t *testing.T) {
	api := selectionAPI(t)
	var added atomic.Bool
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/v2/artists/7/relationships/albums" && !added.Load() {
			fmt.Fprint(w, `{"data":[{"type":"albums","id":"31"}]}`)
			return
		}
		api(w, r)
	}, "collection.read")
	// The fixture runner needs just the origin of the existing personal server.
	f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
	args := strings.Fields("select --from artist:7 --exclude favorites --from playlist:repeat --clean --order bpm:desc --section gym:8m:130-145")
	before, _ := f.run(t, 0, append(args, "--save-rules", "Gym", "--fields", "title", "--json")...)
	var saved, got, expected cli.Result
	if json.Unmarshal([]byte(before), &saved) != nil || len(saved.Data) != 1 {
		t.Fatal(before)
	}
	_, diag := f.run(t, 2, "select", "--from", "album:32", "--save-rules", "Gym")
	if !strings.Contains(diag, "Gym 2") {
		t.Fatal(diag)
	}
	added.Store(true)
	raw, _ := f.run(t, 0, "select", "--rules", "Gym", "--fields", "id", "--json")
	t.Log(raw)
	direct, _ := f.run(t, 0, append(args, "--fields", "id", "--json")...)
	if json.Unmarshal([]byte(raw), &got) != nil || json.Unmarshal([]byte(direct), &expected) != nil || !reflect.DeepEqual(got.Data, []cli.Row{{"id": "106"}, {"id": "105"}}) || !reflect.DeepEqual(got.Report, expected.Report) || reflect.DeepEqual(got.Report, saved.Report) {
		t.Fatalf("got %s, expected %s", raw, direct)
	}
}

func TestT19G15K14Access(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	directoryRun(t, rt, 3, "select", "--rules", "Gym")
	directoryRun(t, rt, 3, "select", "--from", "album:31", "--save-rules", "Gym")
	for _, opt := range []string{"--save-rules Other", "--from favorites", "--exclude favorites", "--order bpm", "--clean"} {
		directoryRun(t, rt, 2, strings.Fields("select --rules Gym "+opt)...)
	}
	rt = personalFixture(t, selectionAPI(t), "collection.read")
	directoryRun(t, rt, 0, "select", "--from", "album:31", "--exclude", "favorites", "--save-rules", "Gym")
	delete(rt.Gates.Enabled, "collection list")
	_, diag := directoryRun(t, rt, 1, "select", "--rules", "Gym")
	if !strings.Contains(diag, "UNAVAILABLE") {
		t.Fatal(diag)
	}
	rt.Gates.Enabled["collection list"] = true
	session := func(id string, grants ...string) {
		p, err := store.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		if err := p.SaveSession(t.Context(), id, "MX", append([]string{"user.read"}, grants...)); err != nil {
			t.Fatal(err)
		}
	}
	session("u2")
	directoryRun(t, rt, 4, "select", "--rules", "Gym")
	session("u1")
	directoryRun(t, rt, 3, "select", "--rules", "Gym")
	session("u1", "collection.read")
	directoryRun(t, rt, 0, "select", "--rules", "Gym")
}

func TestT19G18NoSave(t *testing.T) {
	rt := personalFixture(t, selectionAPI(t))
	_, diag := directoryRun(t, rt, 1, "select", "--from", "album:many", "--space-artists", "--save-rules", "Gym", "--json")
	if !strings.Contains(diag, "SELECTION_LIMIT") {
		t.Fatal(diag)
	}
	directoryRun(t, rt, 4, "select", "--rules", "Gym")
	directoryRun(t, rt, 6, "select", "--from", "album:missing", "--save-rules", "Gym", "--json")
	directoryRun(t, rt, 4, "select", "--rules", "Gym")
}
