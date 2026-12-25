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
	"time"

	"tidal-cli/internal/cli"
)

type favoriteServer struct {
	sync.Mutex
	saved   map[string][]string
	writes  []string
	failure string
	reads   int
}

func (s *favoriteServer) fixture(t *testing.T) catalogFixture {
	t.Helper()
	s.saved = map[string][]string{}
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		path := r.URL.Path
		if !strings.HasPrefix(path, "/v2/userCollection") {
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+fakeAppToken {
				t.Error("unexpected catalog operation", r.Method, path)
			}
			id := strings.TrimPrefix(path, "/v2/tracks/")
			switch {
			case strings.HasPrefix(path, "/v2/tracks/"):
				version := "Original"
				if id == "102" {
					version = "Live"
				}
				fmt.Fprintf(w, `{"data":{"id":%q,"type":"tracks","attributes":{"title":"Run","version":%q}}}`, id, version)
			case path == "/v2/artists/7":
				fmt.Fprint(w, `{"data":{"id":"7","type":"artists","attributes":{"name":"Sola"}}}`)
			case path == "/v2/albums/7":
				fmt.Fprint(w, `{"data":{"id":"7","type":"albums","attributes":{"title":"Sunrise"}}}`)
			case path == "/v2/playlists/p7" || path == "/v2/playlists/p8":
				fmt.Fprintf(w, `{"data":{"id":%q,"type":"playlists","attributes":{"name":"Gym","accessType":"PUBLIC"},"relationships":{"owners":{"data":[{"type":"users","id":"u2"}]}}}}`, strings.TrimPrefix(path, "/v2/playlists/"))
			case path == "/v2/playlists/p7/relationships/items" || path == "/v2/playlists/p8/relationships/items":
				fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e1"}}]}`)
			default:
				t.Error(path)
			}
			return
		}
		kind := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(path, "/v2/userCollection"), "/me/relationships/items"))
		if !slices.Contains([]string{"albums", "artists", "tracks", "playlists"}, kind) || path != "/v2/userCollection"+strings.ToUpper(kind[:1])+kind[1:]+"/me/relationships/items" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
			t.Error("invalid collection route", path)
			w.WriteHeader(400)
			return
		}
		if r.Method == "GET" {
			s.reads++
			if s.failure == "lost" && len(s.writes) == 2 {
				w.WriteHeader(503)
				return
			}
			rows := []string{}
			for _, id := range s.saved[kind] {
				rows = append(rows, fmt.Sprintf(`{"type":%q,"id":%q}`, kind, id))
			}
			fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(rows, ","))
			return
		}
		b, _ := io.ReadAll(r.Body)
		var body struct{ Data []struct{ ID, Type string } }
		if r.Header.Get("Idempotency-Key") == "" || r.URL.RawQuery != "" || json.Unmarshal(b, &body) != nil || len(body.Data) != 1 || body.Data[0].Type != kind || s.reads < 2 {
			t.Error("invalid mutation", r.Method, string(b))
			w.WriteHeader(400)
			return
		}
		id := body.Data[0].ID
		if string(b) != fmt.Sprintf(`{"data":[{"id":%q,"type":%q}]}`, id, kind) {
			t.Error(string(b))
		}
		s.reads = 0
		s.writes = append(s.writes, r.Method+" "+kind+":"+id)
		if s.failure == "rate" && len(s.writes) == 2 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(429)
			return
		}
		switch r.Method {
		case "POST":
			s.saved[kind] = append(s.saved[kind], id)
		case "DELETE":
			s.saved[kind] = slices.DeleteFunc(s.saved[kind], func(v string) bool { return v == id })
		default:
			t.Error(r.Method)
		}
		if s.failure == "lost" && len(s.writes) == 2 {
			panic(http.ErrAbortHandler)
		}
		w.Write(b)
	}, "collection.read", "collection.write")
	return catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
}

func (s *favoriteServer) expect(t *testing.T, writes ...string) {
	t.Helper()
	s.Lock()
	defer s.Unlock()
	if !slices.Equal(s.writes, writes) {
		t.Fatal(s.writes)
	}
}

func favoritePreview(t *testing.T, f catalogFixture, op string, refs ...string) string {
	t.Helper()
	out, _ := f.run(t, 0, append([]string{"collection", op, "--json"}, refs...)...)
	var result cli.Result
	if json.Unmarshal([]byte(out), &result) != nil || result.Status != "preview" || len(result.Data) != 1 {
		t.Fatal(out)
	}
	row := result.Data[0]
	if row["target"] != "collection" || row["before"] != nil || row["after"] != nil {
		t.Fatal(row)
	}
	changes := row["changes"].([]any)
	if len(changes) != len(refs) {
		t.Fatal(changes)
	}
	if op == "remove" {
		op = "unsave"
	}
	for i, c := range changes {
		item := c.(map[string]any)
		if len(item) != 2 || item["ref"] != refs[i] || item["op"] != op {
			t.Fatal(item)
		}
	}
	id := row["id"].(string)
	if len(id) != 64 {
		t.Fatal(id)
	}
	return id
}

func TestF03F04F06J01CollectionSmoke(t *testing.T) {
	s := new(favoriteServer)
	f := s.fixture(t)
	out, _ := f.run(t, 0, "collection", "save", "track:101")
	if !strings.Contains(out, "Run (Original)") || !strings.Contains(out, "track:101") {
		t.Fatal(out)
	}
	list, _ := f.run(t, 0, "proposal", "list", "--json")
	var r cli.Result
	if json.Unmarshal([]byte(list), &r) != nil || len(r.Data) != 1 {
		t.Fatal(list)
	}
	id := r.Data[0]["id"].(string)
	show, _ := f.run(t, 0, "proposal", "show", id)
	if !strings.Contains(show, "Run (Original)") || !strings.Contains(show, "track:101") {
		t.Fatal(show)
	}
	f.run(t, 4, "proposal", "approve", id[:12])
	s.expect(t)
	f.run(t, 0, "proposal", "approve", id)
	s.expect(t, "POST tracks:101")
	check, _ := f.run(t, 0, "collection", "check", "track:101", "track:102", "--json")
	if json.Unmarshal([]byte(check), &r) != nil || len(r.Data) != 2 || r.Data[0]["saved"] != true || r.Data[1]["saved"] != false {
		t.Fatal(check)
	}
	noop, _ := f.run(t, 0, "collection", "save", "track:101", "track:101", "--json")
	if !strings.Contains(noop, `"status":"unchanged"`) || !strings.Contains(noop, `"id":null`) || !strings.Contains(noop, `"skipped":[{"input":1,"reason":"already saved"},{"input":2,"reason":"repeated input"}]`) {
		t.Fatal(noop)
	}
	id = favoritePreview(t, f, "remove", "track:101")
	f.run(t, 0, "proposal", "show", id)
	f.run(t, 0, "proposal", "approve", id)
	s.expect(t, "POST tracks:101", "DELETE tracks:101")
	check, _ = f.run(t, 0, "collection", "check", "track:101", "--json")
	if !strings.Contains(check, `"saved":false`) {
		t.Fatal(check)
	}
	for _, p := range []string{"p7", "p8"} {
		result := f.page(t, "entry", "playlist", "entries", p, "--all")
		if len(result.Data) != 1 || result.Data[0]["id"] != "101" || result.Data[0]["entryId"] != "e1" {
			t.Fatal(result)
		}
	}
}

func TestF05CollectionKinds(t *testing.T) {
	s := new(favoriteServer)
	f := s.fixture(t)
	var writes []string
	for _, op := range []string{"save", "remove"} {
		id := favoritePreview(t, f, op, "album:7", "playlist:p7", "artist:7", "track:102")
		show, _ := f.run(t, 0, "proposal", "show", id)
		for _, label := range []string{"Sunrise", "Gym · owner u2", "Sola", "Run (Live)"} {
			if !strings.Contains(show, label) {
				t.Fatal(show)
			}
		}
		s.expect(t, writes...)
		f.run(t, 0, "proposal", "approve", id)
		method := "POST"
		if op == "remove" {
			method = "DELETE"
		}
		for _, ref := range []string{"albums:7", "playlists:p7", "artists:7", "tracks:102"} {
			writes = append(writes, method+" "+ref)
		}
		s.expect(t, writes...)
		source, _ := f.run(t, 0, "show", "playlist:p7", "--json")
		if !strings.Contains(source, `"ownerId":"u2"`) || !strings.Contains(source, `"id":"p7"`) {
			t.Fatal(source)
		}
	}
}

func TestJ05CollectionDriftExpiry(t *testing.T) {
	s := new(favoriteServer)
	f := s.fixture(t)
	id := favoritePreview(t, f, "save", "track:101")
	s.Lock()
	s.saved["tracks"] = []string{"101"}
	s.Unlock()
	f.run(t, 5, "proposal", "approve", id)
	id = favoritePreview(t, f, "remove", "track:101")
	f.now = f.now.Add(30 * time.Minute)
	f.run(t, 4, "proposal", "approve", id)
	s.expect(t)
}

func TestJ07J08CollectionPartial(t *testing.T) {
	for _, failure := range []string{"rate", "lost"} {
		t.Run(failure, func(t *testing.T) {
			s := &favoriteServer{failure: failure}
			f := s.fixture(t)
			id := favoritePreview(t, f, "save", "track:101", "track:102", "track:103")
			f.run(t, 0, "proposal", "show", id)
			s.expect(t)
			report := func(action string, code int, state, verified, failed, unverified string) {
				t.Helper()
				cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", action, id, "--json")
				var diag bytes.Buffer
				cmd.Stderr = &diag
				out, err := cmd.Output()
				e, ok := err.(*exec.ExitError)
				if !ok || e.ExitCode() != code || !strings.Contains(diag.String(), "error[") {
					t.Fatal(err, diag.String(), string(out))
				}
				var result struct {
					Status string
					Data   []struct {
						ID, State                             string
						Verified, Failed, Pending, Unverified json.RawMessage
					}
				}
				if json.Unmarshal(out, &result) != nil || result.Status != state || len(result.Data) != 1 {
					t.Fatal(string(out))
				}
				row := result.Data[0]
				if row.ID != id || row.State != state || string(row.Verified) != verified || string(row.Failed) != failed || string(row.Unverified) != unverified || string(row.Pending) != "[3]" {
					t.Fatal(string(out))
				}
				s.expect(t, "POST tracks:101", "POST tracks:102")
			}
			if failure == "rate" {
				report("approve", 7, "partial", "[1]", "[2]", "[]")
			} else {
				report("approve", 8, "unverified", "[1]", "[]", "[2]")
				f.run(t, 0, "proposal", "show", id)
				s.Lock()
				s.failure = ""
				s.Unlock()
				report("retry", 7, "partial", "[1,2]", "[]", "[]")
			}
			f.run(t, 0, "proposal", "show", id)
			f.run(t, 4, "proposal", "retry", id)
			favoritePreview(t, f, "save", "track:103")
			s.expect(t, "POST tracks:101", "POST tracks:102")
		})
	}
}

func TestF03CollectionGrants(t *testing.T) {
	for _, grant := range []string{"collection.read", "collection.write"} {
		rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request", r.Method, r.URL) }, grant)
		f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
		f.run(t, 3, "collection", "save", "track:101", "--json")
	}
}
