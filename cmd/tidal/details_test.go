package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"tidal-cli/internal/cli"
)

func TestE02E03E15E16Smoke(t *testing.T) {
	const target = "/v2/playlists/p7"
	const entries = target + "/relationships/items"
	const items = `{"data":[{"id":"101","type":"tracks","meta":{"itemId":"e1"}},{"id":"101","type":"videos","meta":{"itemId":"e2"}}]}`
	const patch = `{"data":{"attributes":%s,"id":"p7","type":"playlists"}}`
	for _, tc := range []struct {
		name                    string
		args                    []string
		method, path, body      string
		visibility, description string
		exit                    int
		status                  string
	}{
		{"description", []string{"edit", "p7", "--description", ""}, "PATCH", target, fmt.Sprintf(patch, `{"description":""}`), "UNLISTED", "", 0, "verified"},
		{"rename", []string{"edit", "p7", "--name", "Run", "--description", "New"}, "PATCH", target, fmt.Sprintf(patch, `{"name":"Run","description":"New"}`), "UNLISTED", "New", 0, "verified"},
		{"public", []string{"edit", "p7", "--visibility", "public"}, "PATCH", target, fmt.Sprintf(patch, `{"accessType":"PUBLIC"}`), "PUBLIC", "Old", 0, "verified"},
		{"unlisted", []string{"edit", "p7", "--visibility", "unlisted"}, "PATCH", target, fmt.Sprintf(patch, `{"accessType":"UNLISTED"}`), "UNLISTED", "Old", 0, "verified"},
		{"clear", []string{"clear", "p7"}, "DELETE", entries, items, "UNLISTED", "Old", 0, "verified"},
		{"delete", []string{"delete", "p7"}, "DELETE", target, "", "", "", 0, "verified"},
		{"denied", []string{"delete", "p7"}, "DELETE", target, "", "", "", 7, "failed"},
		{"rate limited", []string{"delete", "p7"}, "DELETE", target, "", "", "", 8, "unverified"},
		{"lost page", []string{"delete", "p7"}, "DELETE", target, "", "", "", 8, "unverified"},
		{"ownership list drift", []string{"delete", "p7"}, "DELETE", target, "", "", "", 8, "unverified"},
		{"still present", []string{"delete", "p7"}, "DELETE", target, "", "", "", 8, "unverified"},
		{"lost access", []string{"delete", "p7"}, "DELETE", target, "", "", "", 8, "unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sends, owned, readbacks atomic.Int32
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
					t.Error("wrong grant")
				}
				if r.Method != "GET" {
					b, err := io.ReadAll(r.Body)
					if err != nil || sends.Add(1) != 1 || r.Method != tc.method || r.URL.RequestURI() != tc.path || string(b) != tc.body || r.Header.Get("Idempotency-Key") == "" {
						t.Error("unexpected write", r.Method, r.URL, string(b))
						w.WriteHeader(400)
						return
					}
					if tc.name == "denied" {
						w.WriteHeader(403)
						return
					}
					w.WriteHeader(204)
					return
				}
				if r.Header.Get("Cache-Control") != "no-cache, no-store" {
					t.Error("cached evidence")
				}
				sent := sends.Load() != 0
				if sent {
					readbacks.Add(1)
				}
				switch r.URL.Path {
				case target:
					name, description, visibility := "Gym", "Old", "UNLISTED"
					if tc.name == "unlisted" {
						visibility = "PUBLIC"
					}
					if sent {
						description, visibility = tc.description, tc.visibility
						if tc.name == "rename" {
							name = "Run"
						}
					}
					fmt.Fprintf(w, `{"data":{"id":"p7","type":"playlists","attributes":{"name":%q,"description":%q,"accessType":%q},"relationships":{"owners":{"data":[{"id":"u1","type":"users"}]}}}}`, name, description, visibility)
				case entries:
					if sent && tc.name == "clear" {
						fmt.Fprint(w, `{"data":[]}`)
						return
					}
					fmt.Fprint(w, items)
				case "/v2/playlists":
					if !sent || r.URL.Query().Get("filter[owners.id]") != "me" {
						t.Error(r.URL)
					}
					if r.URL.Query().Get("page[cursor]") == "two" {
						if tc.name == "rate limited" {
							w.Header().Set("Retry-After", "41")
							w.WriteHeader(429)
							return
						}
						if tc.name == "lost page" && owned.Load() == 2 {
							w.WriteHeader(404)
							return
						}
						if tc.name == "lost access" {
							w.WriteHeader(403)
							return
						}
						id := "p9"
						if tc.name == "still present" || tc.name == "ownership list drift" && owned.Load() == 2 {
							id = "p7"
						}
						fmt.Fprintf(w, `{"data":[{"id":%q,"type":"playlists","attributes":{"name":"Run"}}]}`, id)
						return
					}
					owned.Add(1)
					fmt.Fprint(w, `{"data":[{"id":"p8","type":"playlists","attributes":{"name":"Gym"}}],"links":{"next":"?page[cursor]=two"}}`)
				default:
					t.Error(r.URL)
					w.WriteHeader(400)
				}
			}, "playlists.read", "playlists.write")
			args := append([]string{"playlist"}, tc.args...)
			preview, _ := directoryRun(t, rt, 0, append(args, "--no-prompt", "--json")...)
			row := preview.Data[0]
			id := row["id"].(string)
			if preview.Status != "preview" || len(id) != 64 || sends.Load() != 0 || row["target"] != "p7" || row["before"].(map[string]any)["entryCount"] != float64(2) {
				t.Fatal(row)
			}
			if tc.args[0] == "delete" && row["after"] != nil {
				t.Fatal(row)
			}
			if tc.name == "clear" {
				changes := row["changes"].([]any)
				if len(changes) != 2 || changes[0].(map[string]any)["entryId"] != "e1" || changes[1].(map[string]any)["entryId"] != "e2" || row["after"].(map[string]any)["entryCount"] != float64(0) {
					t.Fatal(row)
				}
			}
			var out, diag bytes.Buffer
			code := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, []string{"proposal", "approve", id, "--json"})
			var result cli.Result
			if code != tc.exit || sends.Load() != 1 || json.Unmarshal(out.Bytes(), &result) != nil || result.Status != tc.status {
				t.Fatal(code, out.String(), diag.String())
			}
			if tc.name == "rate limited" && (!strings.Contains(diag.String(), "41 seconds before a manual retry") || !strings.Contains(diag.String(), "proposal show") || readbacks.Load() != 2) {
				t.Fatal(diag.String(), readbacks.Load())
			}
			if tc.exit == 0 && (readbacks.Load() != 4 || (tc.name == "delete") != (owned.Load() == 2)) {
				t.Fatal("unexpected readback", readbacks.Load(), owned.Load())
			}
		})
	}
}

func TestE15E16PreviewGuards(t *testing.T) {
	for _, tc := range []struct {
		name, command, id string
		exit              int
	}{
		{"oversized item", "clear", "p7", 4}, {"ambiguous", "delete", "name:Gym", 4}, {"foreign", "delete", "p7", 3}, {"identity", "clear", "p7", 4}, {"empty", "clear", "p7", 0}, {"unchanged", "edit", "p7", 0}, {"missing", "edit", "p7", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("unexpected mutation")
				}
				switch r.URL.Path {
				case "/v2/playlists":
					fmt.Fprint(w, `{"data":[{"type":"playlists","id":"p7","attributes":{"name":"Gym"}},{"type":"playlists","id":"p8","attributes":{"name":"Gym"}}]}`)
				case "/v2/userCollectionPlaylists/me/relationships/items":
					fmt.Fprint(w, `{"data":[]}`)
				case "/v2/playlists/p7":
					owner := "u1"
					if tc.name == "foreign" {
						owner = "u2"
					}
					fmt.Fprintf(w, `{"data":{"id":"p7","type":"playlists","attributes":{"name":"Gym","accessType":"PUBLIC"},"relationships":{"owners":{"data":[{"id":%q,"type":"users"}]}}}}`, owner)
				case "/v2/playlists/p7/relationships/items":
					if tc.name == "oversized item" {
						var items []string
						for i := 1; i <= 51; i++ {
							id := fmt.Sprint(i)
							if i == 51 {
								id = strings.Repeat("x", 37)
							}
							items = append(items, fmt.Sprintf(`{"id":"101","type":"tracks","meta":{"itemId":%q}}`, id))
						}
						fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(items, ","))
						return
					}
					if tc.name == "identity" {
						fmt.Fprint(w, `{"data":[{"id":"101","type":"tracks"}]}`)
						return
					}
					fmt.Fprint(w, `{"data":[]}`)
				default:
					t.Error(r.URL)
				}
			}, "playlists.read", "playlists.write", "collection.read")
			args := []string{"playlist", tc.command, tc.id, "--no-prompt"}
			if tc.name == "unchanged" {
				args = append(args, "--name", "Gym")
			}
			result, diag := directoryRun(t, rt, tc.exit, append(args, "--json")...)
			if tc.exit == 0 && (result.Status != "unchanged" || result.Data[0]["id"] != nil) {
				t.Fatal(result)
			}
			if tc.name == "ambiguous" && (!strings.Contains(diag, "p7") || !strings.Contains(diag, "p8")) {
				t.Fatal(diag)
			}
		})
	}
}
