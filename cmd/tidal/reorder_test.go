package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"tidal-cli/internal/cli"
)

type moveFixture struct {
	sync.Mutex
	order         []string
	writes        []string
	reads, ignore int
	allow         bool
}

func (s *moveFixture) start(t *testing.T, count int) (*runtime, catalogFixture) {
	for i := 1; i <= count; i++ {
		s.order = append(s.order, fmt.Sprintf("%02d", i))
	}
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /v2/playlists/p7":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		case "GET /v2/playlists/p7/relationships/items":
			s.reads++
			var data, included []string
			for _, id := range s.order {
				data = append(data, fmt.Sprintf(`{"type":"tracks","id":%q,"meta":{"itemId":"e%s"}}`, id, id))
				included = append(included, fmt.Sprintf(`{"type":"tracks","id":%q,"attributes":{"title":%q}}`, id, id))
			}
			fmt.Fprintf(w, `{"data":[%s],"included":[%s]}`, strings.Join(data, ","), strings.Join(included, ","))
		case "PATCH /v2/playlists/p7/relationships/items":
			body, err := io.ReadAll(r.Body)
			var patch struct {
				Data []struct {
					ID, Type string
					Meta     struct{ ItemID string }
				}
				Meta *struct{ PositionBefore string }
			}
			if err != nil || !s.allow || s.reads == 0 || r.Header.Get("Idempotency-Key") == "" || r.URL.RawQuery != "" || json.Unmarshal(body, &patch) != nil || len(patch.Data) != 1 {
				t.Error("unexpected PATCH", string(body), err)
				w.WriteHeader(400)
				return
			}
			item := patch.Data[0]
			from := slices.Index(s.order, item.ID)
			if from < 0 || item.Type != "tracks" || item.Meta.ItemID != "e"+item.ID {
				t.Error(string(body))
				w.WriteHeader(400)
				return
			}
			s.writes = append(s.writes, string(body))
			s.reads = 0
			if len(s.writes) != s.ignore {
				s.order = slices.Delete(s.order, from, from+1)
				to := len(s.order)
				if patch.Meta != nil {
					to = slices.Index(s.order, strings.TrimPrefix(patch.Meta.PositionBefore, "e"))
					if to < 0 {
						t.Error(string(body))
						w.WriteHeader(400)
						return
					}
				}
				s.order = slices.Insert(s.order, to, item.ID)
			}
			w.WriteHeader(204)
		default:
			t.Error(r.Method, r.URL)
			w.WriteHeader(404)
		}
	}, "playlists.read", "playlists.write")
	return rt, catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
}

func (s *moveFixture) preview(t *testing.T, out string, want []string, steps int) string {
	t.Helper()
	s.Lock()
	defer s.Unlock()
	var result struct {
		Data []struct {
			ID      string
			Changes []struct{ Op string }
			After   struct {
				Entries []struct{ ID, EntryID string }
			}
		}
	}
	if json.Unmarshal([]byte(out), &result) != nil || len(result.Data) != 1 || len(s.writes) != 0 {
		t.Fatal(out, s.writes)
	}
	p := result.Data[0]
	if len(p.ID) != 64 || len(p.Changes) != steps || len(p.After.Entries) != len(want) {
		t.Fatal(out)
	}
	for i, e := range p.After.Entries {
		if e.ID != want[i] || e.EntryID != "e"+want[i] {
			t.Fatal(out)
		}
	}
	s.allow = true
	s.reads = 0
	return p.ID
}

func TestE11ShuffleSmoke(t *testing.T) {
	s := new(moveFixture)
	rt, f := s.start(t, 4)
	calls := 0
	h := reorderPreview(func(n int, swap func(int, int)) {
		calls++
		if n != 4 {
			t.Fatal(n)
		}
		swap(0, 3)
		swap(1, 3)
	})
	var out bytes.Buffer
	handlers := map[string]cli.Handler{"playlist shuffle": func(ctx context.Context, in cli.Input) error { return h(ctx, rt, in) }}
	if err := cli.Execute(t.Context(), rt.Gates, handlers, cli.Streams{In: strings.NewReader(""), Out: &out, Err: io.Discard}, []string{"playlist", "shuffle", "p7", "--json"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"04", "01", "03", "02"}
	id := s.preview(t, out.String(), want, 3)
	result, _ := f.run(t, 0, "proposal", "approve", id, "--json")
	s.Lock()
	defer s.Unlock()
	if calls != 1 || !slices.Equal(s.order, want) || len(s.writes) != 3 || s.reads == 0 || !strings.Contains(result, `"verified":[1,2,3]`) {
		t.Fatal(result, s.order, s.writes)
	}
}

func TestE17ReverseSmoke(t *testing.T) {
	s := new(moveFixture)
	_, f := s.start(t, 22)
	out, _ := f.run(t, 0, "playlist", "sort", "p7", "--order", "title:desc", "--json")
	want := slices.Clone(s.order)
	slices.Reverse(want)
	id := s.preview(t, out, want, 21)
	shown, _ := f.run(t, 0, "proposal", "show", id)
	if !strings.Contains(shown, "partial order") || !strings.Contains(shown, "Change 21") {
		t.Fatal(shown)
	}
	result, _ := f.run(t, 0, "proposal", "approve", id, "--json")
	s.Lock()
	defer s.Unlock()
	if !slices.Equal(s.order, want) || len(s.writes) != 21 || s.reads == 0 || !strings.Contains(result, `"status":"verified"`) {
		t.Fatal(result, s.order, s.writes)
	}
	for i, body := range s.writes {
		meta := ""
		if i > 0 {
			meta = fmt.Sprintf(`,"meta":{"positionBefore":"e%02d"}`, i)
		}
		if body != fmt.Sprintf(`{"data":[{"id":"%02d","type":"tracks","meta":{"itemId":"e%02d"}}]%s}`, i+1, i+1, meta) {
			t.Fatal(body)
		}
	}
}

func TestE08J09MoveMismatch(t *testing.T) {
	s := &moveFixture{ignore: 2}
	_, f := s.start(t, 5)
	out, _ := f.run(t, 0, "playlist", "move", "p7", "--positions", "4,3,5", "--before", "1", "--json")
	id := s.preview(t, out, []string{"03", "04", "05", "01", "02"}, 3)
	cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", "approve", id, "--json")
	data, err := cmd.Output()
	s.Lock()
	defer s.Unlock()
	if err == nil || cmd.ProcessState.ExitCode() != 8 || len(s.writes) != 2 || s.reads == 0 {
		t.Fatal(err, string(data), s.writes)
	}
	for _, field := range []string{`"verified":[1]`, `"unverified":[2]`, `"pending":[3]`, `"expected"`, `"observed"`} {
		if !bytes.Contains(data, []byte(field)) {
			t.Fatal(string(data))
		}
	}
}

func TestE08MoveNoOp(t *testing.T) {
	s := new(moveFixture)
	_, f := s.start(t, 5)
	for _, args := range [][]string{{"4,5", "--end"}, {"4,3", "--before", "5"}} {
		out, _ := f.run(t, 0, append([]string{"playlist", "move", "p7", "--json", "--positions"}, args...)...)
		if !strings.Contains(out, `"id":null`) || !strings.Contains(out, `"status":"unchanged"`) || !strings.Contains(out, `"changes":[]`) {
			t.Fatal(out)
		}
	}
	f.run(t, 4, "playlist", "move", "p7", "--positions", "1", "--before", "6")
}
