package tidal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

var now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func fixture(t *testing.T, handler http.HandlerFunc) (Reader, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Query().Get("countryCode") != "MX" || r.URL.Query().Has("replaceMedia") {
			t.Error("unexpected request", r.Method, r.URL)
			w.WriteHeader(400)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return Reader{Client: server.Client(), BaseURL: server.URL, Country: "MX", Now: func() time.Time { return now }}, &calls
}

func TestD05OrderedHydration(t *testing.T) {
	b, err := os.ReadFile("testdata/items.json")
	if err != nil {
		t.Fatal(err)
	}
	r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("include") != "items" {
			t.Error(r.URL)
		}
		w.Write(b)
	})
	rows, err := library.ReadAll(t.Context(), r, library.Query{Path: "/v2/playlists/p/relationships/items", Include: []string{"items"}})
	if err != nil || len(rows) != 5 || calls.Load() != 1 {
		t.Fatal(rows, err)
	}
	a := rows[0].Track
	if a == nil || a.Title != "Run" || a.Artists[0].Name != "Ida" || a.Album != "Day" || a.Availability != music.Available || a.BPM != "138.01" || a.Scale != "FUTURE" || *a.Duration != 181250*time.Millisecond || *a.Explicit || a.Popularity != "0" || a.Quality == nil {
		t.Fatal(a)
	}
	if rows[0].ItemID != "e1" || rows[1].Title != "Clip" || rows[2].ItemID != "e3" || !a.Equal(*rows[2].Track) || rows[3].Key.Type != "future" || rows[4].Track.Explicit != nil || rows[4].Track.Availability != music.UnknownAvailability {
		t.Fatal(rows)
	}
}

func TestRegionalEvidence(t *testing.T) {
	rule := object{ResourceKey: music.ResourceKey{Type: "usageRules", ID: "a"}}
	for _, tc := range []struct {
		name, country, from string
		sub                 []string
		want                music.Availability
	}{
		{"current", "MX", now.Format(time.RFC3339), []string{"DJ", "STREAM"}, music.Available},
		{"other", "US", "", []string{"STREAM"}, music.UnknownAvailability},
		{"future", "MX", now.Add(time.Second).Format(time.RFC3339), []string{"STREAM"}, music.UnknownAvailability},
		{"malformed", "MX", "future", []string{"STREAM"}, music.UnknownAvailability},
		{"missing", "MX", "", nil, music.UnknownAvailability},
		{"excluded", "MX", "", []string{"DJ"}, music.Unavailable},
		{"empty", "MX", "", []string{}, music.Unavailable},
	} {
		rule.Attributes = attributes{CountryCode: tc.country, ValidFrom: tc.from, Subscription: tc.sub}
		m := included{rule.ResourceKey: rule}
		if v := m.availability([]object{rule}, "MX", now); v != tc.want {
			t.Errorf("%s: %v", tc.name, v)
		}
	}
	other := object{ResourceKey: music.ResourceKey{Type: "usageRules", ID: "b"}, Attributes: attributes{CountryCode: "MX", Subscription: []string{"STREAM"}}}
	m := included{rule.ResourceKey: rule, other.ResourceKey: other}
	if m.availability([]object{rule, other}, "MX", now) != music.UnknownAvailability {
		t.Fatal("conflicting evidence")
	}
}

func TestA08BoundOffset(t *testing.T) {
	r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		lo, hi, next := 1, 30, "/tracks?page[cursor]=two"
		if r.URL.Query().Get("page[cursor]") == "two" {
			lo, hi, next = 31, 50, ""
		}
		var rows []music.ResourceKey
		for i := lo; i <= hi; i++ {
			rows = append(rows, music.ResourceKey{Type: "tracks", ID: fmt.Sprint(i)})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": rows, "links": map[string]string{"next": next}})
	})
	q := library.Query{Path: "/v2/tracks", Source: "tracks", Filter: "even", Match: func(v library.Resource) bool { return v.Position%2 == 0 }}
	a, e := library.Read(t.Context(), r, q, library.Options{})
	if e != nil || !a.Complete || a.Next == "" || len(a.Rows) != 20 || calls.Load() != 2 {
		t.Fatal(a, e)
	}
	bad := q
	bad.Filter = "odd"
	if _, e = library.Read(t.Context(), r, bad, library.Options{Cursor: a.Next}); !errors.Is(e, library.ErrCursor) {
		t.Fatal(e)
	}
	if _, e = library.Read(t.Context(), r, q, library.Options{Limit: 3, Cursor: a.Next}); !errors.Is(e, library.ErrCursor) {
		t.Fatal(e)
	}
	b, e := library.Read(t.Context(), r, q, library.Options{Cursor: a.Next})
	if e != nil || !b.Complete || b.Next != "" || len(b.Rows) != 5 || b.Rows[0].Position != 42 || calls.Load() != 3 {
		t.Fatal(b, e)
	}
	all, e := library.ReadAll(t.Context(), r, q)
	if e != nil || !reflect.DeepEqual(append(a.Rows, b.Rows...), all) {
		t.Fatal(all, e)
	}
}

func TestK11InterruptedTraversal(t *testing.T) {
	for _, tc := range []struct {
		name, last  string
		calls, rows int
		reason      string
	}{
		{"foreign", "http://invalid.example/v2/tracks", 1, 1, "untrusted"},
		{"loop", "?page=2", 2, 2, "Repeated"},
		{"missing", "", 2, 1, "Missing"},
		{"mismatch", "", 2, 1, "inconsistent"},
		{"redirect", "", 2, 1, "HTTP 302"},
		{"rate", "", 3, 2, "at least 12 seconds before a manual retry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				page := r.URL.Query().Get("page")
				next, revision := "?page=2", "1"
				if tc.name == "foreign" || page != "" {
					switch tc.name {
					case "missing":
						fmt.Fprint(w, "{}")
						return
					case "mismatch":
						revision = "2"
					case "redirect":
						http.Redirect(w, r, "/unexpected", 302)
						return
					case "rate":
						if page == "3" {
							w.Header().Set("Retry-After", "12")
							w.WriteHeader(429)
							return
						}
						next = "?page=3"
					default:
						next = tc.last
					}
				}
				fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"a"}],"links":{"next":%q},"meta":{"revision":%q}}`, next, revision)
			})
			q := library.Query{Path: "/v2/tracks", Source: "source"}
			result, e := library.Read(t.Context(), r, q, library.Options{All: true})
			if e == nil || result.Complete || len(result.Rows) != tc.rows || len(result.Issues) != 1 || result.Issues[0].Input != "source" || !strings.Contains(result.Issues[0].Reason, tc.reason) || int(calls.Load()) != tc.calls {
				t.Fatal(result, e, calls.Load())
			}
			if tc.name == "rate" && result.Next == "" {
				t.Fatal("lost resume position")
			}
			if rows, e := library.ReadAll(t.Context(), r, q); e == nil || rows != nil {
				t.Fatal("required read exposed partial result")
			}
		})
	}
}

func TestK11DelayedPage(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("page") {
			cancel()
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"data":[{"type":"tracks","id":"x"}],"links":{"next":"?page=2"}}`)
	})
	out, e := library.Read(ctx, r, library.Query{Path: "/v2/tracks"}, library.Options{All: true})
	if !errors.Is(e, context.Canceled) || out.Complete || len(out.Issues) != 1 || len(out.Rows) != 1 || calls.Load() != 2 {
		t.Fatal(out, e)
	}
}

func TestA08RelationshipAndDrift(t *testing.T) {
	var changed atomic.Bool
	r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("include") != "tracks" {
			t.Error("missing relationship")
		}
		if r.URL.Path == "/v2/searchResults/result/relationships/tracks" {
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"c"}]}`)
			return
		}
		id := "a"
		if changed.Load() {
			id = "z"
		}
		fmt.Fprintf(w, `{"data":[{"type":"searchResults","id":"result","relationships":{"tracks":{"data":[{"type":"tracks","id":%q},{"type":"tracks","id":"b"}],"links":{"next":"/searchResults/result/relationships/tracks?page[cursor]=2"}}}}]}`, id)
	})
	q := library.Query{Source: "run", Path: "/v2/searchResults", Relationship: "tracks"}
	first, e := library.Read(t.Context(), r, q, library.Options{Limit: 1})
	if e != nil || !first.Complete || first.Next == "" || first.Rows[0].Key.ID != "a" {
		t.Fatal(first, e)
	}
	changed.Store(true)
	_, e = library.Read(t.Context(), r, q, library.Options{Limit: 1, Cursor: first.Next})
	if !errors.Is(e, library.ErrPage) {
		t.Fatal(e)
	}
	changed.Store(false)
	rows, e := library.ReadAll(t.Context(), r, q)
	if e != nil || len(rows) != 3 || rows[2].Key.ID != "c" || calls.Load() != 4 {
		t.Fatal(rows, e)
	}
}

func TestD05WrongSource(t *testing.T) {
	for _, next := range []string{
		"/v2/playlists/other/relationships/items?page=2",
		"/v2/playlists/p/relationships/items?filter[self][matchesQuery]=other",
		"?page=2&countryCode=US",
		"?page=2&replaceMedia=items",
	} {
		r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"a"}],"links":{"next":%q}}`, next)
		})
		out, e := library.Read(t.Context(), r, library.Query{Path: "/v2/playlists/p/relationships/items", Params: map[string][]string{"filter[self][matchesQuery]": {"Run"}}}, library.Options{All: true})
		if !errors.Is(e, errLink) || out.Complete || calls.Load() != 1 || len(out.Rows) != 1 || out.Next != "" {
			t.Fatal(next, out, e)
		}
	}
}

func TestIncompleteUsageRules(t *testing.T) {
	for _, tc := range []struct {
		extra, next string
		want        music.Availability
	}{
		{"", "", music.UnknownAvailability},
		{`,{"type":"usageRules","id":"b","attributes":{"subscription":[]}}`, "", music.UnknownAvailability},
		{`,{"type":"usageRules","id":"b","attributes":{"countryCode":" ","subscription":[]}}`, "", music.UnknownAvailability},
		{`,{"type":"usageRules","id":"b","attributes":{"countryCode":"US","subscription":[]}}`, "", music.Available},
		{`,{"type":"usageRules","id":"b","attributes":{"countryCode":"US","subscription":[]}}`, "more", music.UnknownAvailability},
	} {
		data := fmt.Sprintf(`{"data":{"type":"tracks","id":"101","relationships":{"usageRules":{"data":[{"type":"usageRules","id":"a"},{"type":"usageRules","id":"b"}],"links":{"next":%q}}}},"included":[{"type":"usageRules","id":"a","attributes":{"countryCode":"MX","subscription":["STREAM"]}}%s]}`, tc.next, tc.extra)
		page, err := decodePage(strings.NewReader(data), library.Query{}, true, "MX", now)
		if err != nil || page.Rows[0].Track.Availability != tc.want {
			t.Fatal(tc, page, err)
		}
	}
}

func TestCycleAcrossCursorSlices(t *testing.T) {
	var retry atomic.Bool
	r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		cursor := r.URL.Query().Get("page[cursor]")
		if cursor == "c" && !retry.Swap(true) {
			w.WriteHeader(503)
			return
		}
		next := "b"
		if cursor == "b" {
			next = "c"
		}
		fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"a"},{"type":"tracks","id":"b"}],"links":{"next":"?page[cursor]=%s"}}`, next)
	})
	opt := library.Options{Limit: 1}
	q := library.Query{Path: "/v2/tracks"}
	for i := 1; i <= 6; i++ {
		page, err := library.Read(t.Context(), r, q, opt)
		if i == 5 {
			if err == nil || page.Next != opt.Cursor || page.Complete {
				t.Fatal(page, err)
			}
			page, err = library.Read(t.Context(), r, q, opt)
		}
		if len(page.Rows) != 1 || page.Rows[0].Position != i {
			t.Fatal(page, err)
		}
		if i == 6 {
			if !errors.Is(err, library.ErrLoop) || page.Complete || page.Next != "" || calls.Load() != 7 {
				t.Fatal(page, err)
			}
		} else if err != nil || !page.Complete || page.Next == "" {
			t.Fatal(page, err)
		}
		opt.Cursor = page.Next
	}
}
