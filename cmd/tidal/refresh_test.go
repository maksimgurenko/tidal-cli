package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const refreshRule = `{"type":"usageRules","id":"r","attributes":{"countryCode":"MX","subscription":["STREAM"]}}`

func refreshTrack(id string) string {
	return fmt.Sprintf(`{"type":"tracks","id":%q,"relationships":{"usageRules":{"data":{"type":"usageRules","id":"r"}}}}`, id)
}

func TestI06I07C13J17RefreshSmoke(t *testing.T) {
	for _, mode := range []string{"verified", "stale", "uncertain", "refused", "incomplete", "shortage", "rights"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			var items []string
			for n := 1; n <= 50; n++ {
				items = append(items, fmt.Sprintf(`{"type":"tracks","id":"%d","meta":{"itemId":"e%d"}}`, n, n))
			}
			original := slices.Clone(items)
			var seeds []string
			writes, reads := 0, 0
			changed := false
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				path := r.URL.Path
				if strings.HasPrefix(path, "/v2/tracks/") && r.Method == "GET" {
					if r.Header.Get("Authorization") != "Bearer "+fakeAppToken || r.URL.Query().Get("countryCode") != "MX" {
						t.Error("wrong catalog credentials or country")
					}
					id, _, similar := strings.Cut(strings.TrimPrefix(path, "/v2/tracks/"), "/relationships/similarTracks")
					if !similar {
						if changed && mode == "rights" {
							fmt.Fprintf(w, `{"data":%s,"included":[%s]}`, refreshTrack(id), strings.Replace(refreshRule, `["STREAM"]`, `[]`, 1))
							return
						}
						fmt.Fprintf(w, `{"data":%s,"included":[%s]}`, refreshTrack(id), refreshRule)
						return
					}
					seeds = append(seeds, id)
					if changed {
						t.Error("reranked after preview")
						fmt.Fprint(w, `{"data":[]}`)
						return
					}
					refreshSuggestions(w, r, id, mode)
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
					t.Error("wrong playlist credentials")
				}
				switch r.Method + " " + path {
				case "GET /v2/playlists/p7":
					fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
				case "GET /v2/playlists/p7/relationships/items":
					reads++
					fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(items, ","))
				case "POST /v2/playlists/p7/relationships/items", "DELETE /v2/playlists/p7/relationships/items":
					body, _ := io.ReadAll(r.Body)
					idx := writes/2 + 2
					writes++
					if !changed || reads < 2 || r.Header.Get("Idempotency-Key") == "" {
						t.Error("write without approval or matched reads", writes)
					}
					reads = 0
					if writes%2 == 1 {
						expected := fmt.Sprintf(`{"data":[{"id":"%d","type":"tracks"}],"meta":{"onDuplicates":"ADD","positionBefore":"e%d"}}`, idx+99, idx+1)
						if r.Method != "POST" || string(body) != expected {
							t.Error(string(body), expected)
						}
						if writes == 3 {
							switch mode {
							case "uncertain":
								panic(http.ErrAbortHandler)
							case "refused":
								w.WriteHeader(403)
								return
							}
						}
						entry := fmt.Sprintf(`{"type":"tracks","id":"%d","meta":{"itemId":"new%d"}}`, idx+99, idx)
						items = slices.Insert(items, idx, entry)
						fmt.Fprintf(w, `{"data":[%s]}`, entry)
					} else {
						expected := fmt.Sprintf(`{"data":[{"id":"%d","type":"tracks","meta":{"itemId":"e%d"}}]}`, idx+1, idx+1)
						if r.Method != "DELETE" || string(body) != expected || items[idx+1] != original[idx] {
							t.Error(string(body), expected)
						}
						items = slices.Delete(items, idx+1, idx+2)
						fmt.Fprint(w, `{"data":[]}`)
					}
				default:
					t.Error(r.Method, path)
					w.WriteHeader(404)
				}
			}, "playlists.read", "playlists.write")
			f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
			args := strings.Fields("playlist refresh p7 --count 10 --protect 1,2 --json")
			if mode == "incomplete" || mode == "shortage" {
				code := 1
				if mode == "shortage" {
					code = 4
				}
				f.run(t, code, args...)
				out, _ := f.run(t, 0, "proposal", "list", "--json")
				mu.Lock()
				defer mu.Unlock()
				if writes != 0 || !strings.Contains(out, `"data":[]`) || len(seeds) != 51 {
					t.Fatal(out, writes, seeds)
				}
				return
			}
			id := reviewRefresh(t, f, args)
			mu.Lock()
			if len(seeds) != 51 || seeds[0] != "1" || seeds[50] != "50" || writes != 0 {
				t.Error(seeds, writes)
			}
			changed = true
			if mode == "stale" {
				items[0], items[1] = items[1], items[0]
			}
			mu.Unlock()
			expectedWrites := 20
			switch mode {
			case "stale", "rights":
				_, diag := f.run(t, 5, "proposal", "approve", id, "--json")
				if !strings.Contains(diag, "STALE") {
					t.Fatal(diag)
				}
				expectedWrites = 0
			case "uncertain", "refused":
				expectedWrites = 3
				code, part := 8, `"unverified":[3]`
				if mode == "refused" {
					code, part = 7, `"failed":[3]`
				}
				cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", "approve", id, "--json")
				body, err := cmd.Output()
				if cmd.ProcessState.ExitCode() != code || !bytes.Contains(body, []byte(part)) {
					t.Fatal(err, string(body))
				}
				report, _ := f.run(t, 0, "proposal", "show", id, "--json")
				if !strings.Contains(report, part) || !strings.Contains(report, `"verified":[1,2]`) || !strings.Contains(report, `"pending":[4,5,6`) {
					t.Fatal(report)
				}
			default:
				report, _ := f.run(t, 0, "proposal", "approve", id, "--json")
				if !strings.Contains(report, `"status":"verified"`) {
					t.Fatal(report)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if writes != expectedWrites || len(items) != 50 || len(seeds) != 51 {
				t.Fatal(writes, len(items), seeds)
			}
			if expectedWrites == 3 && items[3] != original[3] {
				t.Fatal(items)
			}
			if expectedWrites == 20 && (!slices.Equal(items[:2], original[:2]) || !slices.Equal(items[12:], original[12:])) {
				t.Fatal(items)
			}
		})
	}
}

func reviewRefresh(t *testing.T, f catalogFixture, args []string) string {
	t.Helper()
	out, _ := f.run(t, 0, args...)
	var preview struct {
		Data []struct {
			ID      string
			Changes []struct{ Op, Ref, EntryID, BeforeEntryID string }
			After   struct {
				Entries []struct{ ID, EntryID string }
			}
		}
	}
	if json.Unmarshal([]byte(out), &preview) != nil || len(preview.Data) != 1 {
		t.Fatal(out)
	}
	p := preview.Data[0]
	if len(p.Changes) != 20 || len(p.After.Entries) != 50 || len(p.ID) != 64 {
		t.Fatal(out)
	}
	for i, e := range p.After.Entries {
		if i < 2 || i >= 12 {
			if e.EntryID != fmt.Sprintf("e%d", i+1) {
				t.Fatal(i, e)
			}
			continue
		}
		add, del := p.Changes[(i-2)*2], p.Changes[(i-2)*2+1]
		if e.ID != strconv.Itoa(i+99) || add.Op != "add" || add.Ref != "track:"+e.ID || add.BeforeEntryID != fmt.Sprintf("e%d", i+1) || del.Op != "remove" || del.EntryID != add.BeforeEntryID || del.Ref != "track:"+strconv.Itoa(i+1) {
			t.Fatal(i, e, add, del)
		}
	}
	shown, _ := f.run(t, 0, "proposal", "show", p.ID, "--json")
	if !strings.Contains(shown, `"beforeEntryId":"e3"`) || !strings.Contains(shown, `"ref":"track:110"`) {
		t.Fatal(shown)
	}
	return p.ID
}

func refreshSuggestions(w http.ResponseWriter, r *http.Request, id, mode string) {
	switch id {
	case "1":
		rows := []string{refreshTrack("50"), `{"type":"tracks","id":"unknown"}`}
		for n := 101; n <= 110; n++ {
			if mode != "shortage" || n < 110 {
				rows = append(rows, refreshTrack(strconv.Itoa(n)))
			}
		}
		fmt.Fprintf(w, `{"data":[%s],"included":[%s]}`, strings.Join(rows, ","), refreshRule)
	case "50":
		if !r.URL.Query().Has("page[cursor]") {
			fmt.Fprint(w, `{"data":[],"links":{"next":"?page[cursor]=late"}}`)
		} else if mode == "incomplete" {
			w.WriteHeader(503)
		} else {
			fmt.Fprintf(w, `{"data":[%s],"included":[%s]}`, refreshTrack("101"), refreshRule)
		}
	default:
		fmt.Fprint(w, `{"data":[]}`)
	}
}

func TestI06RefreshLimits(t *testing.T) {
	f := newInsertFixture(t)
	f.mu.Lock()
	for i := 1; i <= 50; i++ {
		f.entries = append(f.entries, fmt.Sprintf(`{"type":"tracks","id":"%d","meta":{"itemId":"e%d"}}`, i, i))
	}
	f.mu.Unlock()
	for _, tc := range []struct{ args, want string }{
		{"--count 13", "26 mutation requests"},
		{"--count 50 --protect 1,2", "48 eligible"},
		{"--count 1 --protect 51", "protected position"},
	} {
		_, diag := f.run(t, 4, strings.Fields("playlist refresh p7 --json "+tc.args)...)
		if !strings.Contains(diag, tc.want) {
			t.Fatal(diag)
		}
	}
	out, _ := f.run(t, 0, "proposal", "list", "--json")
	if !strings.Contains(out, `"data":[]`) || f.writeCount() != 0 {
		t.Fatal(out)
	}
}
