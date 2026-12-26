package main

import (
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
	"tidal-cli/internal/review"
)

func TestI03E07DedupeSmoke(t *testing.T) {
	s := &removalServer{items: secondCopy, after: []removalItem{{"A", "a1"}, {"B", "b1"}, {"C", "c1"}}, expected: removeA}
	f := s.fixture(t)
	out, _ := f.run(t, 0, "playlist", "dedupe", "p7", "--json")
	row := checkPipePreview(t, f, []byte(out), nil, []string{"track:A"})
	if row["changes"].([]any)[0].(map[string]any)["entryId"] != "a2" {
		t.Fatal(out)
	}
	s.check(t, false)
	f.run(t, 0, "proposal", "approve", row["id"].(string))
	s.check(t, true)
	out, _ = f.run(t, 0, "playlist", "dedupe", "p7", "--json")
	if !strings.Contains(out, `"status":"unchanged"`) || !strings.Contains(out, `"id":null`) {
		t.Fatal(out)
	}
}

func TestI08K08RotatePipe(t *testing.T) {
	f := pipeFixture(t, "")
	raw, _ := f.run(t, 0, strings.Fields("select --from playlist:p4 --bpm 130-145 --duration 16m --order bpm --fields id --json")...)
	var src cli.Result
	if err := json.Unmarshal([]byte(raw), &src); err != nil || src.Report == nil {
		t.Fatal(err, raw)
	}
	cmd := fixtureCommand(t, f.profile, f.server, f.now, "playlist", "rotate", "p8", "--stdin", "--max-size", "3", "--json")
	cmd.Stdin = strings.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	checkPipePreview(t, f, out, src.Report, []string{"track:105", "track:101", "track:106", "track:103"})
}

func TestI08RotateRefusal(t *testing.T) {
	f := newInsertFixture(t)
	f.mu.Lock()
	f.entries = []string{`{"type":"tracks","id":"101","meta":{"itemId":"e1"}}`}
	f.mu.Unlock()
	_, diag := f.run(t, 4, "playlist", "rotate", "p7", "102", "--protect", "1", "--max-size", "1")
	if !strings.Contains(diag, "only 0 original entries eligible") {
		t.Fatal(diag)
	}
	_, diag = f.run(t, 4, "playlist", "rotate", "p7", "101", "109", "110", "--max-size", "3")
	if !strings.Contains(diag, "input 2") || !strings.Contains(diag, "unavailable") || !strings.Contains(diag, "unknown") {
		t.Fatal(diag)
	}
	f.mu.Lock()
	for i := 2; i <= 100; i++ {
		f.entries = append(f.entries, fmt.Sprintf(`{"type":"tracks","id":"101","meta":{"itemId":"e%d"}}`, i))
	}
	f.mu.Unlock()
	_, diag = f.run(t, 4, "playlist", "rotate", "p7", "102", "--max-size", "100")
	out, _ := f.run(t, 0, "proposal", "list", "--json")
	if !strings.Contains(diag, "101 entries (limit 100)") || !strings.Contains(out, `"data":[]`) || f.writeCount() != 0 {
		t.Fatal(diag, out)
	}
}

func TestI08J06RotateSmoke(t *testing.T) {
	const (
		a    = `{"type":"tracks","id":"101","meta":{"itemId":"a"}}`
		b    = `{"type":"tracks","id":"102","meta":{"itemId":"b"}}`
		c    = `{"type":"tracks","id":"103","meta":{"itemId":"c"}}`
		post = `{"data":[{"id":"103","type":"tracks"}],"meta":{"onDuplicates":"FAIL"}}`
		del  = `{"data":[{"id":"102","type":"tracks","meta":{"itemId":"b"}}]}`
	)
	for _, mode := range []string{"success", "lost", "blocked before approval", "blocked after addition", "rate after addition"} {
		t.Run(mode, func(t *testing.T) {
			lost := mode == "lost"
			var mu sync.Mutex
			items := []string{a, b}
			var sent []review.Request
			reads := 0
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.Method + " " + r.URL.Path {
				case "GET /v2/playlists/p7":
					fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
				case "GET /v2/tracks/103":
					fmt.Fprint(w, `{"data":{"type":"tracks","id":"103","relationships":{"usageRules":{"data":{"type":"usageRules","id":"r"}}}},"included":[{"type":"usageRules","id":"r","attributes":{"countryCode":"MX","subscription":["STREAM"]}}]}`)
				case "GET /v2/playlists/p7/relationships/items":
					if lost && len(sent) > 0 {
						w.WriteHeader(503)
						return
					}
					if len(sent) == 1 && reads >= 2 && mode == "rate after addition" {
						w.Header().Set("Retry-After", "43")
						w.WriteHeader(429)
						return
					}
					if mode == "blocked before approval" && reads >= 2 || mode == "blocked after addition" && len(sent) == 1 && reads >= 2 {
						items[1] = strings.Replace(b, `"itemId":"b"`, `"itemId":"b","accessLimitation":"BLOCKED"`, 1)
					}
					reads++
					fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(items, ","))
				case "POST /v2/playlists/p7/relationships/items", "DELETE /v2/playlists/p7/relationships/items":
					body, _ := io.ReadAll(r.Body)
					wire := review.Request{Method: r.Method, Path: r.URL.Path, Body: string(body), Key: r.Header.Get("Idempotency-Key")}
					sent = append(sent, wire)
					if wire.Key == "" || reads < 2 || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
						t.Error(wire, reads)
					}
					reads = 0
					if len(sent) == 1 && wire.Method == "POST" && wire.Body == post {
						items = append(items, c)
						if lost {
							panic(http.ErrAbortHandler)
						}
						fmt.Fprintf(w, `{"data":[%s]}`, c)
					} else if len(sent) == 2 && !lost && wire.Method == "DELETE" && wire.Body == del {
						items = []string{a, c}
						fmt.Fprint(w, `{"data":[]}`)
					} else {
						t.Error(wire)
						w.WriteHeader(400)
					}
				default:
					t.Error(r.Method, r.URL)
					w.WriteHeader(404)
				}
			}, "playlists.read", "playlists.write")
			f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
			out, _ := f.run(t, 0, "playlist", "rotate", "p7", "101", "103", "103", "--max-size", "2", "--protect", "1", "--json")
			row := checkPipePreview(t, f, []byte(out), nil, []string{"track:103", "track:102"})
			if len(row["skipped"].([]any)) != 2 || row["after"].(map[string]any)["entryCount"] != float64(2) {
				t.Fatal(row)
			}
			mu.Lock()
			if len(sent) > 0 {
				t.Error("premature write")
			}
			mu.Unlock()
			id := row["id"].(string)
			if mode == "blocked before approval" {
				_, diag := f.run(t, 5, "proposal", "approve", id, "--json")
				mu.Lock()
				defer mu.Unlock()
				if !strings.Contains(diag, "eligibleTrackPositions") || len(sent) != 0 {
					t.Fatal(diag, sent)
				}
				return
			}
			if mode == "blocked after addition" || mode == "rate after addition" {
				cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", "approve", id, "--json")
				result, err := cmd.CombinedOutput()
				mu.Lock()
				defer mu.Unlock()
				if err == nil || cmd.ProcessState.ExitCode() != 7 || len(sent) != 1 || sent[0].Method != "POST" || !strings.Contains(string(result), `"verified":[1]`) {
					t.Fatal(err, string(result), sent)
				}
				if mode == "rate after addition" && !strings.Contains(string(result), "43 seconds before a manual retry") {
					t.Fatal(string(result))
				}
				return
			}
			if lost {
				cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", "approve", id, "--json")
				result, err := cmd.Output()
				if err == nil || cmd.ProcessState.ExitCode() != 8 {
					t.Fatal(err, string(result))
				}
				shown, _ := f.run(t, 0, "proposal", "show", id, "--json")
				if !strings.Contains(shown, `"unverified":[1]`) || !strings.Contains(shown, `"pending":[2]`) {
					t.Fatal(shown)
				}
				mu.Lock()
				writes := slices.Clone(sent)
				mu.Unlock()
				if len(writes) != 1 {
					t.Fatal(writes)
				}
				replacementJournal(t, id, writes)
				return
			}
			out, _ = f.run(t, 0, "proposal", "approve", id, "--json")
			mu.Lock()
			defer mu.Unlock()
			if !strings.Contains(out, `"verified":[1,2]`) || len(sent) != 2 || !slices.Equal(items, []string{a, c}) || reads < 2 {
				t.Fatal(out, items, sent)
			}
		})
	}
}

func TestI08RotateThirty(t *testing.T) {
	f := newInsertFixture(t)
	f.mu.Lock()
	for i := 1; i <= 30; i++ {
		f.entries = append(f.entries, fmt.Sprintf(`{"type":"tracks","id":"%d","meta":{"itemId":"e%d"}}`, i, i))
	}
	f.mu.Unlock()
	out, _ := f.run(t, 0, "playlist", "rotate", "p7", "101", "102", "103", "104", "105", "--max-size", "30", "--json")
	row := checkPipePreview(t, f.catalogFixture, []byte(out), nil, []string{"track:101", "track:102", "track:103", "track:104", "track:105", "track:1", "track:2", "track:3", "track:4", "track:5"})
	for i, v := range row["changes"].([]any) {
		change := v.(map[string]any)
		if i < 5 && (change["op"] != "add" || change["request"] != float64(1)) || i >= 5 && (change["op"] != "remove" || change["request"] != float64(2)) {
			t.Fatal(change)
		}
	}
	if row["after"].(map[string]any)["entryCount"] != float64(30) || f.writeCount() != 0 {
		t.Fatal(row)
	}
}
