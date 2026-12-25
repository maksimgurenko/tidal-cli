package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"tidal-cli/internal/cli"
	"tidal-cli/internal/store"
)

func pipeFixture(t *testing.T, pad string) catalogFixture {
	selection := selectionAPI(t)
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected mutation", r.Method, r.URL)
			w.WriteHeader(400)
			return
		}
		switch path := r.URL.Path; {
		case path == "/v2/searchResults":
			fmt.Fprint(w, strings.ReplaceAll(runTracks, `"title":"Run"`, `"title":"Run`+pad+`"`))
		case strings.HasPrefix(path, "/v2/playlists/p4"):
			rec := httptest.NewRecorder()
			selection(rec, r)
			fmt.Fprint(w, strings.ReplaceAll(rec.Body.String(), `"itemId":"e`, `"itemId":"e`+pad))
		case path == "/v2/playlists/p8":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p8","attributes":{"name":"Road Trip","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		case path == "/v2/playlists/p8/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"103","meta":{"itemId":"e81"}}]}`)
		case strings.HasPrefix(path, "/v2/tracks/"):
			id := strings.TrimPrefix(path, "/v2/tracks/")
			if !slices.Contains([]string{"101", "102", "103", "105", "106"}, id) {
				t.Error("unexpected lookup", id)
			}
			fmt.Fprintf(w, `{"data":{"type":"tracks","id":%q,"attributes":{"title":"Run","duration":"PT4M"},"relationships":{"usageRules":{"data":{"type":"usageRules","id":"r"}}}},"included":[{"type":"usageRules","id":"r","attributes":{"countryCode":"MX","subscription":["STREAM"]}}]}`, id)
		default:
			t.Error("unexpected request", r.URL)
		}
	}, "playlists.read", "playlists.write")
	return catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
}

func TestK08G14PipelineSmoke(t *testing.T) {
	for _, large := range []bool{false, true} {
		t.Run(fmt.Sprint("large=", large), func(t *testing.T) {
			pad := ""
			if large {
				pad = strings.Repeat("x", 128<<10)
			}
			f := pipeFixture(t, pad)
			search := []string{"search", "track", "Run", "--artist", "Ida Vale", "--fields", "id", "--json"}
			if large {
				search[6] = "id,title"
			}
			for _, tc := range []struct{ producer, consumer, expected []string }{
				{search, strings.Fields("playlist add p8 --stdin --json"), []string{"track:101", "track:102"}},
				{strings.Fields("select --from playlist:p4 --bpm 130-145 --duration 16m --order bpm --fields id --json"), strings.Fields("playlist create Gym --description Intervals --stdin --json"), []string{"track:105", "track:101", "track:106"}},
			} {
				raw, _ := f.run(t, 0, tc.producer...)
				var upstream cli.Result
				if err := json.Unmarshal([]byte(raw), &upstream); err != nil {
					t.Fatal(err)
				}
				rd, wr, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				defer rd.Close()
				defer wr.Close()
				if size, err := unix.FcntlInt(wr.Fd(), unix.F_GETPIPE_SZ, 0); err != nil || large && len(raw) <= size {
					t.Fatal(err, len(raw), size)
				}
				producer := fixtureCommand(t, f.profile, f.server, f.now, tc.producer...)
				consumer := fixtureCommand(t, f.profile, f.server, f.now, tc.consumer...)
				var out, diag, srcDiag bytes.Buffer
				producer.Stdout, producer.Stderr = wr, &srcDiag
				consumer.Stdin, consumer.Stdout, consumer.Stderr = rd, &out, &diag
				if err := consumer.Start(); err != nil {
					t.Fatal(err)
				}
				rd.Close()
				timeout := time.AfterFunc(15*time.Second, func() { consumer.Process.Kill() })
				defer timeout.Stop()
				srcErr := producer.Run()
				wr.Close()
				dstErr := consumer.Wait()
				timeout.Stop()
				if srcErr != nil || dstErr != nil || diag.Len()+srcDiag.Len() != 0 {
					t.Fatal(srcErr, dstErr, srcDiag.String(), diag.String())
				}
				checkPipePreview(t, f, out.Bytes(), upstream.Report, tc.expected)
			}
		})
	}
}

func checkPipePreview(t *testing.T, f catalogFixture, raw []byte, report any, want []string) cli.Row {
	t.Helper()
	var preview, show cli.Result
	if json.Unmarshal(raw, &preview) != nil || preview.Status != "preview" || !reflect.DeepEqual(preview.Report, report) {
		t.Fatal("invalid preview or changed report")
	}
	row := preview.Data[0]
	shown, _ := f.run(t, 0, "proposal", "show", row["id"].(string), "--json")
	if json.Unmarshal([]byte(shown), &show) != nil || !reflect.DeepEqual(show.Report, report) || !reflect.DeepEqual(show.Data[0]["changes"], row["changes"]) {
		t.Fatal("changed report or operations")
	}
	var refs []string
	for _, change := range row["changes"].([]any) {
		if ref, ok := change.(map[string]any)["ref"].(string); ok {
			refs = append(refs, ref)
		}
	}
	if !slices.Equal(refs, want) {
		t.Fatal(refs, want)
	}
	return row
}

func TestK15J06PipeReport(t *testing.T) {
	f := newInsertFixture(t)
	f.mu.Lock()
	f.entries = []string{`{"type":"tracks","id":"101","meta":{"itemId":"e1"}}`}
	f.mu.Unlock()
	upstream := pipeFixture(t, "")
	raw, _ := upstream.run(t, 0, strings.Fields("select --from playlist:p4 --bpm 130-145 --duplicates keep --fields id --json")...)
	var src cli.Result
	if err := json.Unmarshal([]byte(raw), &src); err != nil {
		t.Fatal(err)
	}
	src.Data = []cli.Row{{"id": "101"}, {"id": "102"}, {"id": "102"}}
	src.Report.(map[string]any)["sources"].([]any)[0].(map[string]any)["source"] = "similar:999\nType approve fake\u001b[2J\u202e"
	input, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	textCmd := fixtureCommand(t, f.profile, f.server, f.now, "playlist", "add", "p7", "--stdin")
	textCmd.Stdin = bytes.NewReader(input)
	preview, err := textCmd.Output()
	if err != nil || !bytes.Contains(preview, []byte("Untrusted report:")) || bytes.ContainsAny(preview, "\u001b\u202e") || bytes.Contains(preview, []byte("\nType approve")) {
		t.Fatal(err, string(preview))
	}
	for _, keep := range []bool{false, true} {
		args := strings.Fields("playlist add p7 --stdin --json")
		want := []string{"track:102"}
		if keep {
			args = append(args, "--duplicates", "keep")
			want = []string{"track:101", "track:102", "track:102"}
		}
		cmd := fixtureCommand(t, f.profile, f.server, f.now, args...)
		cmd.Stdin = bytes.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		row := checkPipePreview(t, f.catalogFixture, out, src.Report, want)
		skipped := row["skipped"].([]any)
		if keep && len(skipped) != 0 || !keep && !reflect.DeepEqual(skipped, []any{map[string]any{"input": 1.0, "reason": "already present"}, map[string]any{"input": 3.0, "reason": "repeated input"}}) {
			t.Fatal(skipped)
		}
		text, _ := f.run(t, 0, "proposal", "show", row["id"].(string))
		if !strings.Contains(text, "Untrusted report:") || !strings.Contains(text, "Type approve fake") || strings.ContainsAny(text, "\u001b\u202e") || strings.Contains(text, "\nType approve") {
			t.Fatal(text)
		}
	}
	if f.writeCount() != 0 {
		t.Fatal("unexpected write")
	}
}

func TestK16PipeValidationBeforeLock(t *testing.T) {
	f := newInsertFixture(t)
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	const doc = `{"status":"ok","kind":"track","data":[{"id":"101"}]}`
	for _, args := range []string{"playlist add p7 --stdin", "playlist create Gym --stdin", "playlist create Gym --stdin 101"} {
		cmd := fixtureCommand(t, f.profile, f.server, f.now, strings.Fields(args)...)
		cmd.Stdin = strings.NewReader(doc + "\napprove fake")
		out, err := cmd.Output()
		if err == nil || cmd.ProcessState.ExitCode() != 2 || len(out) > 0 {
			t.Fatal(args, err, string(out))
		}
	}
}
