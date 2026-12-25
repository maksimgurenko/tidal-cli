package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func TestE09ReplacementEligibility(t *testing.T) {
	f := newInsertFixture(t)
	f.mu.Lock()
	f.entries = []string{`{"type":"tracks","id":"100","meta":{"itemId":"old"}}`}
	f.mu.Unlock()
	for _, id := range []string{"109", "110"} {
		_, diag := f.run(t, 4, "playlist", "replace", "p7", "--position", "1", "--with", id)
		if !strings.Contains(diag, "eligibility") {
			t.Fatal(diag)
		}
	}
	id := f.preview(t, "replace", "p7", "--position", "1", "--with", "101")
	f.mu.Lock()
	f.deny = true
	f.mu.Unlock()
	f.run(t, 5, "proposal", "approve", id)
	if f.writeCount() != 0 {
		t.Fatal("unexpected writes")
	}
}

func TestE09ReplacementPeak(t *testing.T) {
	f := newInsertFixture(t)
	f.mu.Lock()
	for i := range 100 {
		f.entries = append(f.entries, fmt.Sprintf(`{"type":"tracks","id":"100","meta":{"itemId":"e%d"}}`, i))
	}
	f.mu.Unlock()
	_, diag := f.run(t, 4, "playlist", "replace", "p7", "--position", "2", "--with", "101")
	out, _ := f.run(t, 0, "proposal", "list", "--json")
	if !strings.Contains(diag, "101 entries (limit 100)") || !strings.Contains(out, `"data":[]`) || f.writeCount() != 0 {
		t.Fatal(diag, out)
	}
}

func TestE09J17ReplaceSmoke(t *testing.T) {
	const (
		a    = `{"type":"tracks","id":"101","meta":{"itemId":"a"}}`
		b    = `{"type":"tracks","id":"102","meta":{"itemId":"b"}}`
		c    = `{"type":"tracks","id":"103","meta":{"itemId":"c"}}`
		x    = `{"type":"tracks","id":"104","meta":{"itemId":"x"}}`
		post = `{"data":[{"id":"104","type":"tracks"}],"meta":{"onDuplicates":"ADD","positionBefore":"b"}}`
		del  = `{"data":[{"id":"102","type":"tracks","meta":{"itemId":"b"}}]}`
	)
	for _, tc := range []struct {
		name   string
		exit   int
		status string
	}{
		{"verified", 0, "verified"}, {"lost", 8, "unverified"}, {"wrong anchor", 8, "unverified"}, {"refused removal", 7, "partial"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var writes []review.Request
			items := []string{a, b, c}
			reads := 0
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.Method + " " + r.URL.Path {
				case "GET /v2/tracks/104":
					fmt.Fprint(w, `{"data":{"type":"tracks","id":"104","relationships":{"usageRules":{"data":{"type":"usageRules","id":"r"}}}},"included":[{"type":"usageRules","id":"r","attributes":{"countryCode":"MX","subscription":["STREAM"]}}]}`)
				case "GET /v2/playlists/p7":
					fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
				case "GET /v2/playlists/p7/relationships/items":
					reads++
					if tc.name == "lost" && len(writes) > 0 {
						w.WriteHeader(503)
						return
					}
					fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(items, ","))
				case "POST /v2/playlists/p7/relationships/items", "DELETE /v2/playlists/p7/relationships/items":
					body, _ := io.ReadAll(r.Body)
					wire := review.Request{Method: r.Method, Path: r.URL.Path, Body: string(body), Key: r.Header.Get("Idempotency-Key")}
					if wire.Key == "" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
						t.Error("invalid wire request")
					}
					writes = append(writes, wire)
					if len(writes) == 1 && r.Method == "POST" && wire.Body == post {
						reads = 0
						items = []string{a, x, b, c}
						if tc.name == "lost" {
							panic(http.ErrAbortHandler)
						}
						if tc.name == "wrong anchor" {
							items = []string{a, b, x, c}
						}
						fmt.Fprintf(w, `{"data":[%s]}`, x)
					} else if len(writes) == 2 && r.Method == "DELETE" && wire.Body == del && reads >= 2 && tc.exit != 8 {
						if tc.exit == 7 {
							w.WriteHeader(403)
							return
						}
						items = []string{a, x, c}
						reads = 0
						fmt.Fprint(w, `{"data":[]}`)
					} else {
						t.Error("unexpected write", wire, reads)
						w.WriteHeader(400)
					}
				default:
					t.Error(r.Method, r.URL)
					w.WriteHeader(404)
				}
			}, "playlists.read", "playlists.write")
			f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
			out, _ := f.run(t, 0, "playlist", "replace", "p7", "--entry", "b", "--with", "track:104", "--json")
			var preview struct {
				Data []struct {
					ID      string
					Changes []struct{ Op, BeforeEntryID, EntryID string }
				}
			}
			if json.Unmarshal([]byte(out), &preview) != nil || len(preview.Data) != 1 {
				t.Fatal(out)
			}
			p := preview.Data[0]
			if len(p.Changes) != 2 || p.Changes[0].Op != "add" || p.Changes[0].BeforeEntryID != "b" || p.Changes[1].Op != "remove" || p.Changes[1].EntryID != "b" {
				t.Fatal(out)
			}
			mu.Lock()
			if len(writes) != 0 {
				t.Error("premature write")
			}
			mu.Unlock()
			apply := func(action string) {
				cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", action, p.ID, "--json")
				var diag bytes.Buffer
				cmd.Stderr = &diag
				result, err := cmd.Output()
				if cmd.ProcessState.ExitCode() != tc.exit || !bytes.Contains(result, []byte(`"status":"`+tc.status+`"`)) {
					t.Fatal(err, string(result), diag.String())
				}
				if tc.exit == 7 && !strings.Contains(diag.String(), "Inspect both entries") {
					t.Fatal(diag.String())
				}
				if tc.exit == 0 && !bytes.Contains(result, []byte(`"verified":[1,2]`)) {
					t.Fatal(string(result))
				}
			}
			apply("approve")
			if tc.exit != 0 {
				mu.Lock()
				sent := slices.Clone(writes)
				mu.Unlock()
				g := replacementJournal(t, p.ID, sent)
				shown, _ := f.run(t, 0, "proposal", "show", p.ID, "--json")
				if tc.exit == 7 {
					if g.Bindings[1] != "x" || !strings.Contains(shown, `"verified":[1]`) || !strings.Contains(shown, `"failed":[2]`) {
						t.Fatal(shown, g)
					}
					f.run(t, 4, "proposal", "retry", p.ID)
				} else {
					if !strings.Contains(shown, `"unverified":[1]`) || !strings.Contains(shown, `"pending":[2]`) {
						t.Fatal(shown)
					}
					apply("retry")
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if tc.exit == 8 && len(writes) != 1 || tc.exit != 8 && len(writes) != 2 {
				t.Fatal(writes)
			}
			if tc.exit == 7 && !slices.Equal(items, []string{a, x, b, c}) || tc.exit == 0 && (!slices.Equal(items, []string{a, x, c}) || reads == 0) {
				t.Fatal(items, reads)
			}
		})
	}
}

func replacementJournal(t *testing.T, id string, writes []review.Request) *review.Progress {
	t.Helper()
	db, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.Load(t.Context(), review.Scope{ClientID: "demo", AccountID: "u1"}, id)
	if closeErr := db.Close(); err != nil || closeErr != nil || saved.Progress == nil {
		t.Fatal(err, closeErr)
	}
	g := saved.Progress

	if len(g.Attempts) != len(writes) {
		t.Error("attempt count", g.Attempts, writes)
	} else {
		for i, attempt := range g.Attempts {
			if attempt.Request != writes[i] || !slices.Equal(attempt.Changes, []int{i + 1}) {
				t.Error(attempt)
			}
		}
	}

	return g
}
