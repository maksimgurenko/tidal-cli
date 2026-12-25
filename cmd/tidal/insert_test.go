package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	"tidal-cli/internal/cli"
)

type insertFixture struct {
	catalogFixture
	mu                      sync.Mutex
	description, visibility string
	entries                 []string
	writes                  []string
	lost, deny, offline     bool
	omitLast                bool
}

func newInsertFixture(t *testing.T) *insertFixture {
	t.Helper()
	return newInsertFixtureWithSources(t, nil)
}

func newInsertFixtureWithSources(t *testing.T, source func(http.ResponseWriter, *http.Request) bool) *insertFixture {
	t.Helper()
	f := &insertFixture{visibility: "UNLISTED"}
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		path := r.URL.Path
		if r.Method == "GET" {
			if r.Header.Get("Cache-Control") != "no-cache, no-store" {
				t.Error("cached read")
			}
			if source != nil && source(w, r) {
				return
			}
			if strings.HasPrefix(path, "/v2/tracks/") {
				if r.Header.Get("Authorization") != "Bearer "+fakeAppToken || r.URL.Query().Get("countryCode") != "MX" || !slices.Contains(r.URL.Query()["include"], "usageRules") {
					t.Error("wrong eligibility route", r.URL)
				}
				id := strings.TrimPrefix(path, "/v2/tracks/")
				sub := `["STREAM"]`
				if f.deny || id == "109" {
					sub = "[]"
				}
				if id == "110" {
					sub = "null"
				}
				fmt.Fprintf(w, `{"data":{"type":"tracks","id":%q,"attributes":{"title":"Song %s","duration":"PT4M","isrc":"shared"},"relationships":{"usageRules":{"data":{"type":"usageRules","id":"r"}}}},"included":[{"type":"usageRules","id":"r","attributes":{"countryCode":"MX","subscription":%s}}]}`, id, id, sub)
				return
			}
			if f.offline {
				w.WriteHeader(503)
				return
			}
			switch path {
			case "/v2/playlists/p7":
				fmt.Fprintf(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":%q,"description":%q},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`, f.visibility, f.description)
			case "/v2/playlists/p7/relationships/items":
				fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(f.entries, ","))
			default:
				t.Error("unexpected read", r.URL)
			}
			return
		}
		if r.Method != "POST" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || r.Header.Get("Idempotency-Key") == "" {
			t.Error("unexpected write", r.Method, r.URL)
		}
		b, _ := io.ReadAll(r.Body)
		f.writes = append(f.writes, string(b))
		switch path {
		case "/v2/playlists":
			if f.lost {
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7"}}`)
		case "/v2/playlists/p7/relationships/items":
			var req struct {
				Data []struct{ ID, Type string }
				Meta struct{ PositionBefore, OnDuplicates string }
			}
			if json.Unmarshal(b, &req) != nil || len(req.Data) > 50 || len(req.Data) == 0 {
				t.Error(string(b))
				w.WriteHeader(400)
				return
			}
			pos := len(f.entries)
			if anchor := req.Meta.PositionBefore; anchor != "" {
				pos = slices.IndexFunc(f.entries, func(s string) bool { return strings.Contains(s, `"itemId":"`+anchor+`"`) })
				if pos < 0 {
					t.Error("anchor", anchor)
					w.WriteHeader(400)
					return
				}
			}
			var added []string
			for i, d := range req.Data {
				if d.Type != "tracks" {
					t.Error(d)
				}
				added = append(added, fmt.Sprintf(`{"type":"tracks","id":%q,"meta":{"itemId":"e%d"}}`, d.ID, len(f.entries)+i+1))
			}
			if f.omitLast {
				added = added[:len(added)-1]
				f.entries = slices.Insert(f.entries, pos, added...)
				fmt.Fprintf(w, `{"data":[%s],"meta":{"skipped":[{"id":%q,"type":"tracks","reason":"NOT_FOUND"}]}}`, strings.Join(added, ","), req.Data[len(added)].ID)
				return
			}
			f.entries = slices.Insert(f.entries, pos, added...)
			if f.lost {
				f.offline = true
				panic(http.ErrAbortHandler)
			}
			fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(added, ","))
		default:
			t.Error("wrong target", path)
		}
	}, "playlists.read", "playlists.write")
	f.catalogFixture = catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
	return f
}

func (f *insertFixture) preview(t *testing.T, args ...string) string {
	t.Helper()
	out, _ := f.run(t, 0, append(append([]string{"playlist"}, args...), "--json")...)
	var r cli.Result
	if json.Unmarshal([]byte(out), &r) != nil || r.Status != "preview" {
		t.Fatal(out)
	}
	id := r.Data[0]["id"].(string)
	shown, _ := f.run(t, 0, "proposal", "show", id)
	if !strings.Contains(shown, id) {
		t.Fatal(shown)
	}
	return id
}

func (f *insertFixture) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.writes)
}

func TestE01E04E05J06InsertSmoke(t *testing.T) {
	f := newInsertFixture(t)
	f.mu.Lock()
	f.description = "Intervals"
	f.mu.Unlock()
	id := f.preview(t, "create", "Gym", "101", "102", "--description", "Intervals")
	shown, _ := f.run(t, 0, "proposal", "show", id)
	if !strings.Contains(shown, "Song 101") || !strings.Contains(shown, "8:00") || f.writeCount() > 0 {
		t.Fatal(shown)
	}
	out, _ := f.run(t, 0, "proposal", "approve", id, "--json")
	if !strings.Contains(out, `"created":{"id":"p7","link":"https://tidal.com/playlist/p7"}`) || !strings.Contains(out, `"verified":[1,2,3]`) {
		t.Fatal(out)
	}
	id = f.preview(t, "add", "p7", "101", "track:103", "103", "--at", "2")
	shown, _ = f.run(t, 0, "proposal", "show", id)
	if !strings.Contains(shown, "already present") || !strings.Contains(shown, "repeated input") || f.writeCount() != 2 {
		t.Fatal(shown)
	}
	f.run(t, 0, "proposal", "approve", id)
	unchanged, _ := f.run(t, 0, "playlist", "add", "p7", "103", "--json")
	if !strings.Contains(unchanged, `"status":"unchanged"`) || !strings.Contains(unchanged, `"id":null`) {
		t.Fatal(unchanged)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.writes, []string{
		`{"data":{"attributes":{"accessType":"UNLISTED","description":"Intervals","name":"Gym"},"type":"playlists"}}`,
		`{"data":[{"id":"101","type":"tracks"},{"id":"102","type":"tracks"}],"meta":{"onDuplicates":"FAIL"}}`,
		`{"data":[{"id":"103","type":"tracks"}],"meta":{"onDuplicates":"FAIL","positionBefore":"e2"}}`,
	}) || len(f.entries) != 3 || !strings.Contains(f.entries[1], `"id":"103"`) || !strings.Contains(f.entries[2], `"itemId":"e2"`) {
		t.Fatal(f.writes, f.entries)
	}
}

func TestE19InsertEligibility(t *testing.T) {
	f := newInsertFixture(t)
	_, diag := f.run(t, 4, "playlist", "create", "Gym", "101", "109", "110", "--json")
	if !strings.Contains(diag, "input 2") || !strings.Contains(diag, "unavailable") || !strings.Contains(diag, "input 3") || !strings.Contains(diag, "unknown") {
		t.Fatal(diag)
	}
	out, _ := f.run(t, 0, "proposal", "list", "--json")
	if !strings.Contains(out, `"data":[]`) {
		t.Fatal(out)
	}
	id := f.preview(t, "create", "Gym", "101", "102")
	f.mu.Lock()
	f.deny = true
	f.mu.Unlock()
	f.run(t, 5, "proposal", "approve", id)
	f.run(t, 4, "proposal", "approve", id)
	if f.writeCount() != 0 {
		t.Fatal(f.writes)
	}
}

func TestJ08J15LostInsertSmoke(t *testing.T) {
	for _, create := range []bool{false, true} {
		t.Run(fmt.Sprint(create), func(t *testing.T) {
			f := newInsertFixture(t)
			args := []string{"add", "p7", "101"}
			if create {
				args = []string{"create", "Gym", "101"}
			}
			id := f.preview(t, args...)
			f.mu.Lock()
			f.lost = true
			f.mu.Unlock()
			uncertain := func(op string) {
				var diag bytes.Buffer
				cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", op, id, "--json")
				cmd.Stderr = &diag
				b, err := cmd.Output()
				if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 8 || !bytes.Contains(b, []byte(`"unverified":[1]`)) || create && (!bytes.Contains(b, []byte(`"pending":[2]`)) || !strings.Contains(diag.String(), "--scope owned")) {
					t.Fatal(err, string(b), diag.String())
				}
			}
			uncertain("approve")
			f.run(t, 0, "proposal", "show", id)
			f.mu.Lock()
			f.offline = false
			f.mu.Unlock()
			if create {
				uncertain("retry")
				f.mu.Lock()
				defer f.mu.Unlock()
			} else {
				result, _ := f.run(t, 0, "proposal", "retry", id, "--json")
				f.mu.Lock()
				defer f.mu.Unlock()
				if !strings.Contains(result, `"verified":[1]`) || len(f.entries) != 1 {
					t.Fatal(result, f.entries)
				}
			}
			if len(f.writes) != 1 {
				t.Fatal(f.writes)
			}
		})
	}
}

func TestE01J13CreateBatches(t *testing.T) {
	for _, n := range []int{0, 52} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := newInsertFixture(t)
			f.mu.Lock()
			f.visibility = "PUBLIC"
			f.mu.Unlock()
			args := []string{"create", "Gym", "--visibility", "public", "--duplicates", "keep"}
			for i := range n {
				args = append(args, fmt.Sprint(101+i%3))
			}
			id := f.preview(t, args...)
			f.run(t, 0, "proposal", "approve", id, "--json")
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.writes) != 1+(n+49)/50 || len(f.entries) != n || !strings.Contains(f.writes[0], `"accessType":"PUBLIC","description":""`) {
				t.Fatal(f.writes)
			}
			for i, e := range f.entries {
				if !strings.Contains(e, fmt.Sprintf(`"id":"%d"`, 101+i%3)) {
					t.Fatal(i, e)
				}
			}
			if n > 0 && (!strings.Contains(f.writes[1], `"onDuplicates":"ADD"`) || strings.Count(f.writes[1], "tracks") != 50 || strings.Count(f.writes[2], "tracks") != 2) {
				t.Fatal(f.writes)
			}
		})
	}
}
