package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

type removalItem struct{ track, entry string }

var secondCopy = []removalItem{{"A", "a1"}, {"B", "b1"}, {"A", "a2"}, {"C", "c1"}}

const removeA = `{"data":[{"id":"A","type":"tracks","meta":{"itemId":"a2"}}]}`

// Serve two entries per page, including during verification. The test chooses
// what becomes visible after DELETE independently of the submitted payload.
type removalServer struct {
	sync.Mutex
	items, after                 []removalItem
	lost, swapPageOne, swapAfter bool
	expected                     string
	sent                         review.Request
	lastPages                    int
}

func (s *removalServer) set(items []removalItem, expected string) {
	s.Lock()
	defer s.Unlock()
	s.items, s.expected, s.lastPages = items, expected, 0
}

func (s *removalServer) check(t *testing.T, sent bool) review.Request {
	t.Helper()
	s.Lock()
	defer s.Unlock()
	if (s.sent.Method != "") != sent || s.lastPages < 2 {
		t.Fatal("dispatch and complete reads", s.sent, s.lastPages)
	}
	return s.sent
}

func (s *removalServer) fixture(t *testing.T) catalogFixture {
	t.Helper()
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /v2/playlists/p7":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		case "GET /v2/playlists/p7/relationships/items":
			items := s.items
			next := ""
			switch r.URL.Query().Get("page[cursor]") {
			case "":
				if len(items) > 2 {
					items = items[:2]
					next = `,"links":{"next":"?page[cursor]=two"}`
				}
			case "two":
				if s.swapPageOne {
					s.swapPageOne = false
					s.items = slices.Clone(items)
					s.items[0], s.items[1] = s.items[1], s.items[0]
				}
				items = items[2:]
			default:
				t.Error(r.URL)
				w.WriteHeader(400)
				return
			}
			if next == "" {
				s.lastPages++
			}
			var data, included []string
			for _, item := range items {
				data = append(data, fmt.Sprintf(`{"type":"tracks","id":%q,"meta":{"itemId":%q}}`, item.track, item.entry))
				title := "Run"
				if item.track == "103" {
					title = "Drift"
				}
				isrc := "USABC2400001"
				if item.track == "B" {
					isrc = "USABC2400002"
				}
				included = append(included, fmt.Sprintf(`{"type":"tracks","id":%q,"attributes":{"title":%q,"isrc":%q,"duration":"PT4M"}}`, item.track, title, isrc))
			}
			fmt.Fprintf(w, `{"data":[%s],"included":[%s]%s}`, strings.Join(data, ","), strings.Join(included, ","), next)
		case "DELETE /v2/playlists/p7/relationships/items":
			body, err := io.ReadAll(r.Body)
			key := r.Header.Get("Idempotency-Key")
			if err != nil || s.expected == "" || s.sent.Method != "" || s.lastPages < 2 || string(body) != s.expected || r.URL.RawQuery != "" || key == "" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || r.Header.Get("Content-Type") != "application/vnd.api+json" {
				t.Error("unexpected DELETE", r.URL, string(body), err)
				w.WriteHeader(400)
				return
			}
			s.sent = review.Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(body), Key: key}
			s.lastPages = 0
			if s.lost {
				panic(http.ErrAbortHandler)
			}
			s.items = s.after
			s.swapPageOne = s.swapAfter
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Error(r.Method, r.URL)
			w.WriteHeader(404)
		}
	}, "playlists.read", "playlists.write")
	return catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
}

func previewRemoval(t *testing.T, f catalogFixture, selector, value string, before, after, removed []removalItem) string {
	t.Helper()
	out, _ := f.run(t, 0, "playlist", "remove", "p7", selector, value, "--json")
	type entry struct {
		ID, EntryID string
		Position    int
	}
	var result struct {
		Status string
		Data   []struct {
			ID, State, Target string
			Before, After     struct{ Entries []entry }
			Changes           []struct {
				Op, Ref, EntryID string
				Request          int
			}
		}
	}
	if json.Unmarshal([]byte(out), &result) != nil || result.Status != "preview" || len(result.Data) != 1 {
		t.Fatal(out)
	}
	p := result.Data[0]
	if len(p.ID) != 64 || p.State != "pending" || p.Target != "p7" || len(p.Changes) != len(removed) {
		t.Fatal(out)
	}
	for i, item := range removed {
		c := p.Changes[i]
		if c.Op != "remove" || c.Ref != "track:"+item.track || c.EntryID != item.entry || len(removed) > 1 && c.Request != 1 {
			t.Fatal(out)
		}
	}
	check := func(entries []entry, want []removalItem) {
		if len(entries) != len(want) {
			t.Fatal(out)
		}
		for i, item := range want {
			if entries[i] != (entry{item.track, item.entry, i + 1}) {
				t.Fatal(out)
			}
		}
	}
	check(p.Before.Entries, before)
	check(p.After.Entries, after)
	shown, _ := f.run(t, 0, "proposal", "show", p.ID, "--json")
	if shown != strings.Replace(out, `"status":"preview"`, `"status":"ok"`, 1) {
		t.Fatal(shown, out)
	}
	return p.ID
}

func TestE06E07Removal(t *testing.T) {
	for _, tc := range []struct {
		name, positions, body  string
		before, after, removed []removalItem
		verified               string
	}{
		{"second copy", "3", removeA, secondCopy, []removalItem{{"A", "a1"}, {"B", "b1"}, {"C", "c1"}}, secondCopy[2:3], "[1]"},
		{"ordered batch", "2,4",
			`{"data":[{"id":"B","type":"tracks","meta":{"itemId":"b1"}},{"id":"D","type":"tracks","meta":{"itemId":"d1"}}]}`,
			[]removalItem{{"A", "a1"}, {"B", "b1"}, {"C", "c1"}, {"D", "d1"}},
			[]removalItem{{"A", "a1"}, {"C", "c1"}}, []removalItem{{"B", "b1"}, {"D", "d1"}}, "[1,2]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &removalServer{items: tc.before, after: tc.after}
			f := s.fixture(t)
			id := previewRemoval(t, f, "--positions", tc.positions, tc.before, tc.after, tc.removed)
			if len(tc.removed) == 1 {
				other := previewRemoval(t, f, "--entry", "a2", tc.before, tc.after, tc.removed)
				if other == id {
					t.Fatal("reused proposal")
				}
				f.run(t, 0, "proposal", "reject", other)
			}
			s.check(t, false)
			s.set(tc.before, tc.body)
			out, _ := f.run(t, 0, "proposal", "approve", id, "--json")
			if !strings.Contains(out, `"status":"verified"`) || !strings.Contains(out, `"verified":`+tc.verified) {
				t.Fatal(out)
			}
			s.check(t, true)
		})
	}
}

func TestE07J05RestoredRemovalSmoke(t *testing.T) {
	s := &removalServer{items: secondCopy}
	f := s.fixture(t)
	id := previewRemoval(t, f, "--positions", "3", secondCopy, []removalItem{{"A", "a1"}, {"B", "b1"}, {"C", "c1"}}, secondCopy[2:3])
	swapped := slices.Clone(secondCopy)
	swapped[0], swapped[2] = swapped[2], swapped[0]
	s.set(swapped, "")
	_, diag := f.run(t, 5, "proposal", "approve", id)
	if !strings.Contains(diag, "STALE") {
		t.Fatal(diag)
	}
	s.check(t, false)
	s.set(secondCopy, "")
	f.run(t, 4, "proposal", "approve", id)
	f.run(t, 4, "proposal", "retry", id)
}

func TestE07J09RemovalReconciliation(t *testing.T) {
	for _, scenario := range []string{"wrong survivor", "lost response"} {
		t.Run(scenario, func(t *testing.T) {
			after := []removalItem{{"A", "a1"}, {"B", "b1"}, {"C", "c1"}}
			s := &removalServer{items: secondCopy, after: []removalItem{{"A", "a2"}, {"B", "b1"}, {"C", "c1"}}, lost: scenario == "lost response"}
			f := s.fixture(t)
			id := previewRemoval(t, f, "--positions", "3", secondCopy, after, secondCopy[2:3])
			s.set(secondCopy, removeA)
			cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", "approve", id, "--json")
			out, err := cmd.Output()
			if err == nil || cmd.ProcessState.ExitCode() != 8 || !strings.Contains(string(out), `"unverified":[1]`) || !s.lost && !strings.Contains(string(out), `"differences":`) {
				t.Fatal(err, string(out))
			}
			wire := s.check(t, true)
			db, err := store.Open(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			p, err := db.Load(t.Context(), review.Scope{ClientID: "demo", AccountID: "u1"}, id)
			if closeErr := db.Close(); err != nil || closeErr != nil || p.Progress == nil || len(p.Progress.Attempts) != 1 {
				t.Fatal(err, closeErr, p.Progress)
			}
			a := p.Progress.Attempts[0]
			if a.Request != wire || !slices.Equal(a.Changes, []int{1}) || a.Unsent || !a.At.Equal(f.now) {
				t.Fatal(a, wire)
			}
			f.run(t, 4, "proposal", "retry", id)
			f.run(t, 0, "proposal", "show", id)
			s.set(after, "")
			result, _ := f.run(t, 0, "proposal", "retry", id, "--json")
			if !strings.Contains(result, `"verified":[1]`) {
				t.Fatal(result)
			}
			s.check(t, true)
		})
	}
}

func TestE07D06RemovalSmoke(t *testing.T) {
	before := []removalItem{{"101", "e71"}, {"102", "e72"}, {"101", "e73"}, {"103", "e74"}}
	s := &removalServer{items: before, after: []removalItem{before[0], before[1], before[3]}}
	f := s.fixture(t)
	hits, _ := f.run(t, 0, strings.Fields("playlist entries p7 --track 101 --all --fields position,entryId,id,title")...)
	if !strings.Contains(hits, "e71") || !strings.Contains(hits, "e73") || strings.Contains(hits, "e72") {
		t.Fatal(hits)
	}
	out, _ := f.run(t, 0, "playlist", "remove", "p7", "--entry", "e73", "--no-prompt")
	id := regexp.MustCompile(`[0-9a-f]{64}`).FindString(out)
	shown, _ := f.run(t, 0, "proposal", "show", id)
	initial, final, ok := strings.Cut(shown, "After ·")
	if !ok || !strings.Contains(initial, "4 tracks · 16:00") || !strings.Contains(final, "3 tracks · 12:00") || !slices.Equal(regexp.MustCompile(`e7[1-4]`).FindAllString(final, -1), []string{"e71", "e72", "e74"}) {
		t.Fatal(shown)
	}
	if shown != out || !strings.Contains(shown, `Change 1 · "remove" "track:101" entry "e73"`) {
		t.Fatal(out, shown)
	}
	s.check(t, false)
	s.set(before, `{"data":[{"id":"101","type":"tracks","meta":{"itemId":"e73"}}]}`)
	result, _ := f.run(t, 0, "proposal", "approve", id)
	if !strings.Contains(result, "verified") {
		t.Fatal(result)
	}
	s.check(t, true)
	entries := f.page(t, "entry", "playlist", "entries", "p7", "--all")
	var got []string
	for _, row := range entries.Data {
		got = append(got, row["entryId"].(string))
	}
	if !slices.Equal(got, []string{"e71", "e72", "e74"}) {
		t.Fatal(entries)
	}
}
