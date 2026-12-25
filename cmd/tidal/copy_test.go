package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Source playlists belong to another user. The insertion fixture rejects
// every mutation except creation and insertion into p7.
func copyFixture(t *testing.T) *insertFixture {
	reads := map[string]int{}
	return newInsertFixtureWithSources(t, func(w http.ResponseWriter, r *http.Request) bool {
		id, _, items := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v2/playlists/"), "/relationships/items")
		ids, ok := map[string][]string{
			"aba": {"101", "102", "101"}, "ab": {"101", "102"}, "bc": {"102", "103"},
			"mixed": {"101", "v", "102", "102", "103"}, "unsafe": {"v", "109", "110"}, "partial": {"101", "102"}, "drift": {"101", "102"},
		}[id]
		if id == "p7" && r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
			t.Error("destination requires user credentials")
		}
		if !ok {
			return false
		}
		if r.Header.Get("Authorization") != "Bearer "+fakeAppToken {
			t.Error("expected app credentials", id)
		}
		if !items {
			reads[id]++
			if (id == "ab" || id == "bc") && reads[id] > 2 {
				t.Error("re-read frozen merge source", id)
			}
			fmt.Fprintf(w, `{"data":{"type":"playlists","id":%q,"attributes":{"name":"Source","accessType":"PUBLIC"},"relationships":{"owners":{"data":[{"type":"users","id":"someone"}]}}}}`, id)
			return true
		}
		if r.URL.Query().Get("page[cursor]") == "" {
			fmt.Fprint(w, `{"data":[`+sourceItem(ids[0], 1)+`],"links":{"next":"?page[cursor]=two"}}`)
			return true
		}
		if id == "partial" {
			w.WriteHeader(503)
			return true
		}
		if id == "drift" && reads[id] > 1 {
			ids[1] = "103"
		}
		var rows []string
		for i, track := range ids[1:] {
			rows = append(rows, sourceItem(track, i+2))
		}
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(rows, ","))
		return true
	})
}

func sourceItem(id string, pos int) string {
	typ := "tracks"
	if id == "v" {
		typ = "videos"
	}
	return fmt.Sprintf(`{"type":%q,"id":%q,"meta":{"itemId":"s%d"}}`, typ, id, pos)
}

func checkCopy(t *testing.T, f *insertFixture, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var got []string
	for _, row := range f.entries {
		var e struct{ ID string }
		if err := json.Unmarshal([]byte(row), &e); err != nil {
			t.Fatal(err)
		}
		got = append(got, e.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatal(got, want)
	}
}

func TestE12DuplicateSmoke(t *testing.T) {
	f := copyFixture(t)
	id := f.preview(t, "duplicate", "aba", "--name", "Gym")
	if f.writeCount() != 0 {
		t.Fatal("premature write")
	}
	f.run(t, 0, "proposal", "approve", id)
	checkCopy(t, f, "101", "102", "101")
	f.run(t, 4, "proposal", "approve", id)
	edit := f.preview(t, "add", "p7", "103")
	checkCopy(t, f, "101", "102", "101")
	f.run(t, 0, "proposal", "approve", edit)
	checkCopy(t, f, "101", "102", "101", "103")
	recheck := f.preview(t, "duplicate", "aba", "--name", "Recheck")
	out, _ := f.run(t, 0, "proposal", "show", recheck, "--json")
	f.run(t, 0, "proposal", "reject", recheck)
	if strings.Count(out, `"id":"101"`) != 2 || !strings.Contains(out, `"id":"102"`) || strings.Contains(out, `"id":"103"`) || f.writeCount() != 3 {
		t.Fatal(out)
	}
}

func TestE13MergeSmoke(t *testing.T) {
	f := copyFixture(t)
	f.mu.Lock()
	f.description = "Combined"
	f.visibility = "PUBLIC"
	f.mu.Unlock()
	id := f.preview(t, "merge", "ab", "https://tidal.com/playlist/bc", "--name", "Gym", "--description", "Combined", "--visibility", "public")
	out, _ := f.run(t, 0, "proposal", "show", id, "--json")
	if !strings.Contains(out, `"input":3,"reason":"repeated input"`) || f.writeCount() != 0 {
		t.Fatal(out)
	}
	f.run(t, 0, "proposal", "approve", id)
	checkCopy(t, f, "101", "102", "103")
}

func TestE14CopySmoke(t *testing.T) {
	for _, policy := range []string{"skip", "keep"} {
		t.Run(policy, func(t *testing.T) {
			f := copyFixture(t)
			f.mu.Lock()
			f.entries = []string{sourceItem("101", 1)}
			f.mu.Unlock()
			id := f.preview(t, "copy", "mixed", "--positions", "5,2,4,1,3", "--to", "p7", "--at", "1", "--duplicates", policy)
			out, _ := f.run(t, 0, "proposal", "show", id, "--json")
			if !strings.Contains(out, "not a track") || !strings.Contains(out, "position 2") || f.writeCount() != 0 {
				t.Fatal(out)
			}
			if policy == "skip" && (!strings.Contains(out, `"input":1,"reason":"already present"`) || !strings.Contains(out, `"input":4,"reason":"repeated input"`)) {
				t.Fatal(out)
			}
			f.run(t, 0, "proposal", "approve", id)
			if policy == "skip" {
				checkCopy(t, f, "102", "103", "101")
			} else {
				checkCopy(t, f, "101", "102", "102", "103", "101")
			}
		})
	}
}

func TestCopySelectedAppend(t *testing.T) {
	f := copyFixture(t)
	id := f.preview(t, "copy", "mixed", "--positions", "5,1", "--to", "p7")
	f.run(t, 0, "proposal", "approve", id)
	checkCopy(t, f, "101", "103")
}

func TestCopyRefusals(t *testing.T) {
	f := copyFixture(t)
	f.run(t, 5, "playlist", "duplicate", "drift", "--name", "Gym", "--json")
	f.run(t, 4, "playlist", "duplicate", "mixed", "--name", "Gym", "--json")
	f.run(t, 1, "playlist", "merge", "ab", "partial", "--name", "Gym", "--json")
	f.run(t, 4, "playlist", "copy", "aba", "--positions", "1", "--to", "aba", "--json")
	f.run(t, 4, "playlist", "copy", "aba", "--positions", "4", "--to", "p7", "--json")
	_, diag := f.run(t, 4, "playlist", "merge", "bc", "unsafe", "--name", "Gym", "--json")
	if !strings.Contains(diag, "input 4") || !strings.Contains(diag, "input 5") || !strings.Contains(diag, "unavailable") || !strings.Contains(diag, "unknown") {
		t.Fatal(diag)
	}
	out, _ := f.run(t, 0, "proposal", "list", "--json")
	if !strings.Contains(out, `"data":[]`) || f.writeCount() != 0 {
		t.Fatal(out)
	}
}

func TestCopySourceAccess(t *testing.T) {
	for _, tc := range []struct {
		arg, code       string
		exit, app, user int
	}{
		{"restricted", "PLAYLIST_RESTRICTED", 0, 2, 4},
		{"https://tidal.com/playlist/restricted", "PLAYLIST_RESTRICTED", 3, 1, 0},
		{"restricted", "DENIED", 3, 1, 0},
	} {
		t.Run(tc.arg+tc.code, func(t *testing.T) {
			var app, user int
			f := newInsertFixtureWithSources(t, func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasPrefix(r.URL.Path, "/v2/playlists/restricted") {
					return false
				}
				switch r.Header.Get("Authorization") {
				case "Bearer " + fakeAppToken:
					app++
					w.WriteHeader(403)
					fmt.Fprintf(w, `{"errors":[{"status":"403","code":%q}]}`, tc.code)
				case "Bearer " + fixtureUserToken:
					user++
					if strings.HasSuffix(r.URL.Path, "items") {
						fmt.Fprintf(w, `{"data":[%s]}`, sourceItem("101", 1))
					} else {
						fmt.Fprint(w, `{"data":{"type":"playlists","id":"restricted","attributes":{"name":"Restricted"}}}`)
					}
				default:
					t.Error("unexpected credentials")
				}
				return true
			})
			f.run(t, tc.exit, "playlist", "duplicate", tc.arg, "--name", "Gym", "--json")
			f.mu.Lock()
			defer f.mu.Unlock()
			if app != tc.app || user != tc.user || len(f.writes) != 0 {
				t.Fatal(app, user, f.writes)
			}
		})
	}
}
