package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/cli"
)

// This fixture is deliberately read-only, including during cancelled approvals.
func writeRoutes(t *testing.T) catalogFixture {
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected mutation", r.URL)
			w.WriteHeader(400)
			return
		}
		path := r.URL.Path
		switch {
		case path == "/v2/userCollectionTracks/me/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101"}]}`)
		case strings.HasSuffix(path, "/relationships/similarTracks"):
			fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"104"}],"included":[%s,%s]}`, refreshTrack("104"), refreshRule)
		case strings.HasPrefix(path, "/v2/tracks/"):
			fmt.Fprintf(w, `{"data":%s,"included":[%s]}`, refreshTrack(strings.TrimPrefix(path, "/v2/tracks/")), refreshRule)
		case path == "/v2/playlists/p7" || path == "/v2/playlists/p8":
			fmt.Fprintf(w, `{"data":{"type":"playlists","id":%q,"attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`, strings.TrimPrefix(path, "/v2/playlists/"))
		case path == "/v2/playlists/p7/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"a"}},{"type":"tracks","id":"102","meta":{"itemId":"b"}},{"type":"tracks","id":"101","meta":{"itemId":"c"}}],"included":[{"type":"tracks","id":"101","attributes":{"title":"A"}},{"type":"tracks","id":"102","attributes":{"title":"B"}}]}`)
		case path == "/v2/playlists/p8/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"103","meta":{"itemId":"d"}}]}`)
		default:
			t.Error(path)
			w.WriteHeader(400)
		}
	}, "playlists.read", "playlists.write", "collection.read", "collection.write")
	return catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
}

func TestT44Decisions(t *testing.T) {
	for _, command := range []string{
		"playlist create Gym 103", "playlist add p7 103", "playlist remove p7 --positions 3",
		"playlist edit p7 --name Run", "playlist clear p7", "playlist delete p7",
		"playlist move p7 --positions 2 --before 1", "playlist sort p7 --order title:desc", "playlist shuffle p7",
		"playlist replace p7 --position 1 --with 103", "playlist duplicate p7 --name Run",
		"playlist merge p7 p8 --name Run", "playlist copy p8 --positions 1 --to p7",
		"playlist dedupe p7", "playlist rotate p7 103 --max-size 3", "playlist refresh p7 --count 1",
		"collection save track:103", "collection remove track:101",
	} {
		t.Run(command, func(t *testing.T) {
			f := writeRoutes(t)
			args := strings.Fields(command)
			f.run(t, 2, append(args, "--yes")...)
			// A deterministic permutation prevents a random no-op in this test.
			option := ""
			if args[1] == "shuffle" {
				option = "shuffle"
			}
			preview := func() string {
				out, _ := writeChild(t, f, option, 0, command+" --json")
				var result cli.Result
				if json.Unmarshal([]byte(out), &result) != nil || result.Status != "preview" || len(result.Data) != 1 {
					t.Fatal(out)
				}
				id := result.Data[0]["id"].(string)
				p := readProposal(t, id, "pending", false)
				if p.Command != strings.Join(args[:2], " ") || p.Progress != nil {
					t.Fatal(p)
				}
				return id
			}
			id := preview()
			f.run(t, 0, "proposal", "reject", id)
			f.run(t, 4, "proposal", "approve", id)
			id = preview()
			writeChild(t, f, "cancel", 130, "proposal approve "+id)
			f.run(t, 4, "proposal", "retry", id)
			id = preview()
			expired := f
			expired.now = expired.now.Add(30 * time.Minute)
			expired.run(t, 4, "proposal", "approve", id)
			expired.run(t, 4, "proposal", "retry", id)

			terminal, tty := terminals(t)
			out, stdout := terminals(t)
			cmd := fixtureCommand(t, f.profile, f.server, expired.now, args...)
			cmd.Env = append(cmd.Env, "FIXTURE_WRITE="+option)
			cmd.Stdin, cmd.Stderr, cmd.Stdout = tty, tty, stdout
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer cmd.Process.Kill()
			prompt := readTerminal(t, terminal)
			for !strings.HasSuffix(prompt, ": ") {
				prompt += readTerminal(t, terminal)
			}
			id = regexp.MustCompile(`[0-9a-f]{64}`).FindString(prompt)
			text := readTerminal(t, out)
			for !strings.Contains(text, "Change 1") {
				text += readTerminal(t, out)
			}
			if id == "" || !strings.Contains(text, id) {
				t.Fatal(text, prompt)
			}
			readProposal(t, id, "pending", false)
			if _, err := io.WriteString(terminal, "reject\n"); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			f.run(t, 4, "proposal", "approve", id)
		})
	}
}

func TestT44Producers(t *testing.T) {
	for _, tc := range []struct {
		cmd, expected string
		code          int
	}{
		{"show track:101 track:103", "101 103", 0},
		{"album tracks 31 --all", "102 101", 0},
		{"similar track:101 --limit 1", "103", 0},
		{"similar track:101 --all", "", 6},
		{"radio track:101 --limit 2", "102 101", 0},
		{"mix tracks discovery --all", "B A B", 0},
		{"mix tracks discovery --limit 2", "B A", 0},
		{"mix list --all", "", 0},
		{"collection list track --all", "201 301 302 501", 0},
		{"recommend track:101 track:102 --all", "305 306 307 308 402", 0},
		{"playlist entries p4 --all", "", 0},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			var src catalogFixture
			switch strings.Fields(tc.cmd)[0] {
			case "show":
				src = showFixture(t)
			case "album", "similar", "radio":
				src = discoveryFixture(t)
			case "mix":
				rt := mixFixture(t, false)
				src = catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
			default:
				src = newGym(t, "full").catalogFixture
			}
			doc, _ := src.run(t, tc.code, strings.Fields(tc.cmd+" --json")...)
			dst := newInsertFixture(t)
			cmd := fixtureCommand(t, dst.profile, dst.server, dst.now, strings.Fields("playlist create Gym --stdin --duplicates keep --json")...)
			cmd.Stdin = strings.NewReader(doc)
			var diag bytes.Buffer
			cmd.Stderr = &diag
			out, err := cmd.Output()
			if tc.expected == "" {
				if err == nil || cmd.ProcessState.ExitCode() != 2 || len(out) != 0 || !strings.Contains(diag.String(), "INVALID_STDIN") {
					t.Fatal(err, string(out), diag.String())
				}
				list, _ := dst.run(t, 0, "proposal", "list", "--json")
				if !strings.Contains(list, `"data":[]`) {
					t.Fatal(list)
				}
			} else {
				if err != nil || diag.Len() != 0 {
					t.Fatal(err, doc, diag.String())
				}
				var refs []string
				for _, id := range strings.Fields(tc.expected) {
					refs = append(refs, "track:"+id)
				}
				checkPipePreview(t, dst.catalogFixture, out, nil, refs)
			}
			if dst.writeCount() != 0 {
				t.Fatal("pipe wrote")
			}
		})
	}
}

func TestT44Limits(t *testing.T) {
	for _, tc := range []struct {
		n             int
		command, want string
	}{
		{100, "playlist add p7 999", "101 entries"},
		{27, "playlist sort p7 --order title:desc", "26 mutation requests"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			s := new(moveFixture)
			_, f := s.start(t, tc.n)
			_, diag := f.run(t, 4, strings.Fields(tc.command)...)
			list, _ := f.run(t, 0, "proposal", "list", "--json")
			if !strings.Contains(diag, tc.want) || !strings.Contains(list, `"data":[]`) {
				t.Fatal(diag, list)
			}
		})
	}
}
