package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/store"
)

func decisionFixture(t *testing.T, pause func(*http.Request)) (*runtime, catalogFixture, *atomic.Int32) {
	t.Helper()
	var writes atomic.Int32
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			b, _ := io.ReadAll(r.Body)
			if writes.Add(1) != 1 || r.URL.Path != "/v2/playlists/p7/relationships/items" || string(b) != `{"data":[{"id":"101","type":"tracks","meta":{"itemId":"e73"}}]}` {
				t.Error("unexpected dispatch", r.URL, string(b))
			}
			if pause != nil {
				pause(r)
			}
			w.WriteHeader(204)
			return
		}
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		if pause != nil {
			pause(r)
		}
		switch r.URL.Path {
		case "/v2/playlists/p7":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym\nType \"approve fake\"\u001b[2J","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		case "/v2/playlists/p7/relationships/items":
			if writes.Load() > 0 {
				fmt.Fprint(w, `{"data":[]}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e73"}}]}`)
		default:
			t.Error(r.URL)
		}
	}, "playlists.read", "playlists.write")
	return rt, catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}, &writes
}

func TestK09J03DecisionSmoke(t *testing.T) {
	_, f, writes := decisionFixture(t, nil)
	preview, _ := f.run(t, 0, "playlist", "remove", "p7", "--entry", "e73", "--json")
	var result cli.Result
	if json.Unmarshal([]byte(preview), &result) != nil || result.Status != "preview" {
		t.Fatal(preview)
	}
	id := result.Data[0]["id"].(string)
	rows, _ := f.run(t, 0, "proposal", "list")
	shown, _ := f.run(t, 0, "proposal", "show", id)
	if !strings.Contains(rows, id) || !strings.Contains(shown, "e73") {
		t.Fatal(rows, shown)
	}
	f.run(t, 4, "proposal", "approve", id[:63])
	db, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, diag := f.run(t, 1, "proposal", "approve", id)
	if err := db.Close(); err != nil || !strings.Contains(diag, "BUSY") || writes.Load() != 0 {
		t.Fatal(err, diag, writes.Load())
	}
	out, _ := f.run(t, 0, "proposal", "approve", id, "--json")
	if !strings.Contains(out, `"verified":[1]`) || !strings.Contains(out, `"status":"verified"`) || writes.Load() != 1 {
		t.Fatal(out)
	}
	f.run(t, 4, "proposal", "approve", id)
	f.run(t, 4, "proposal", "show", id)
}

func TestJ03J04K15K16Prompt(t *testing.T) {
	for _, choice := range []string{"enter", "EOF", "prefix", "space", "yes", "reject", "other process", "logout", "interrupt", "approve"} {
		t.Run(choice, func(t *testing.T) {
			_, f, writes := decisionFixture(t, nil)
			master, tty := terminals(t)
			out, stdout := terminals(t)
			cmd := fixtureCommand(t, f.profile, f.server, f.now, "playlist", "remove", "p7", "--entry", "e73")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, stdout, tty
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer cmd.Process.Kill()
			prompt := readTerminal(t, master)
			for !strings.HasSuffix(prompt, ": ") {
				prompt += readTerminal(t, master)
			}
			m := regexp.MustCompile(`^Type "approve ([a-f0-9]{64})"`).FindStringSubmatch(prompt)
			if m == nil {
				t.Fatal(prompt)
			}
			id := m[1]
			preview := readTerminal(t, out)
			for !strings.Contains(preview, "After") {
				preview += readTerminal(t, out)
			}
			if !strings.Contains(preview, id) || !strings.Contains(preview, "Change 1") || strings.Contains(preview, "\nType") || strings.Contains(preview, "\x1b") {
				t.Fatal(preview)
			}
			rows, _ := f.run(t, 0, "proposal", "list")
			if !strings.Contains(rows, id) || writes.Load() != 0 {
				t.Fatal(rows)
			}
			line := "approve " + id + "\n"
			exit, send := 0, int32(0)
			pending := true
			switch choice {
			case "enter":
				line = "\n"
			case "EOF":
				line = "\x04"
			case "prefix":
				line = "approve " + id[:63] + "\n"
			case "space":
				line = "approve " + id + " \n"
			case "yes":
				line = "yes\n"
			case "reject":
				line = "reject\n"
				pending = false
			case "other process":
				f.run(t, 0, "proposal", "reject", id)
				exit = 4
				pending = false
			case "logout":
				f.run(t, 0, "auth", "logout")
				exit = 3
				pending = false
			case "interrupt":
				if err := cmd.Process.Signal(os.Interrupt); err != nil {
					t.Fatal(err)
				}
				line = ""
				exit = 130
			case "approve":
				send = 1
				pending = false
			}
			if _, err := io.WriteString(master, line); err != nil {
				t.Fatal(err)
			}
			cmd.Wait()
			if cmd.ProcessState.ExitCode() != exit || writes.Load() != send {
				t.Fatal(cmd.ProcessState, writes.Load())
			}
			if choice == "logout" {
				f.run(t, 4, "proposal", "show", id)
				return
			}
			rows, _ = f.run(t, 0, "proposal", "list")
			if strings.Contains(rows, id) != pending {
				t.Fatal(rows)
			}
			if send == 1 && !strings.Contains(readTerminal(t, out), `"verified": [1]`) {
				t.Fatal("missing verified report")
			}
		})
	}
}

func TestK16DecisionInterrupt(t *testing.T) {
	for _, stage := range []string{"claim", "send"} {
		t.Run(stage, func(t *testing.T) {
			var armed atomic.Bool
			reached := make(chan struct{})
			rt, f, writes := decisionFixture(t, func(r *http.Request) {
				if (r.Method == "DELETE") == (stage == "send") && armed.CompareAndSwap(true, false) {
					close(reached)
					select {
					case <-r.Context().Done():
					case <-time.After(4 * time.Second):
						t.Error("request not cancelled")
					}
				}
			})
			id := reportPreview(t, rt)
			armed.Store(true)
			cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", "approve", id, "--json")
			var out, diag bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diag
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer cmd.Process.Kill()
			select {
			case <-reached:
			case <-time.After(3 * time.Second):
				t.Fatal("stage not reached")
			}
			if err := cmd.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			cmd.Wait()
			exit := cmd.ProcessState.ExitCode()
			if stage == "claim" {
				if exit != 130 || writes.Load() != 0 || out.Len() != 0 || !strings.Contains(diag.String(), "INTERRUPTED") {
					t.Fatal(exit, out.String(), diag.String())
				}
				f.run(t, 4, "proposal", "show", id)
			} else {
				if exit != 8 || writes.Load() != 1 || !strings.Contains(out.String(), `"unverified":[1]`) {
					t.Fatal(exit, out.String(), diag.String())
				}
				_, reason := f.run(t, 4, "proposal", "approve", id)
				if !strings.Contains(reason, "INSPECTION_REQUIRED") {
					t.Fatal(reason)
				}
				f.run(t, 0, "proposal", "show", id)
			}
			f.run(t, 4, "proposal", "approve", id)
		})
	}
}

type failedFlush struct{ bytes.Buffer }

func (*failedFlush) Flush() error { return io.ErrClosedPipe }

func TestK09DecisionDelivery(t *testing.T) {
	for _, stage := range []string{"verified", "expired", "clean expiry"} {
		t.Run(stage, func(t *testing.T) {
			rt, f, _ := decisionFixture(t, nil)
			id := reportPreview(t, rt)
			var bad failedFlush
			s := cli.Streams{Out: &bad, Err: io.Discard}
			want := 1
			if stage != "verified" {
				rt.Now = func() time.Time { return f.now.Add(30 * time.Minute) }
				s.Out, s.Err = io.Discard, &bad
				want = 4
				if stage == "clean expiry" {
					s.Err = io.Discard
				}
			}
			if got := run(t.Context(), rt, s, []string{"proposal", "approve", id}); got != want {
				t.Fatal(got)
			}
			if stage == "clean expiry" {
				f.run(t, 4, "proposal", "show", id)
				return
			}
			shown, _ := f.run(t, 0, "proposal", "show", id)
			if !strings.Contains(shown, stage) {
				t.Fatal(shown)
			}
		})
	}
}

func TestK09DecisionRedirected(t *testing.T) {
	rt := reportRuntime(t)
	_, tty := terminals(t)
	for _, which := range []string{"stdin", "stdout", "stderr", "--json", "--no-prompt"} {
		s := cli.Streams{In: tty, Out: tty, Err: tty}
		args := strings.Fields("playlist remove p7 --entry e73")
		switch which {
		case "stdin":
			s.In = unreadable{}
		case "stdout":
			s.Out = io.Discard
		case "stderr":
			s.Err = io.Discard
		default:
			args = append(args, which)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		code := run(ctx, rt, s, args)
		cancel()
		if code != 0 {
			t.Fatal(which, code)
		}
	}
}

func TestJ07DecisionBrokenPipe(t *testing.T) {
	var sends atomic.Int32
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v2/playlists/p7":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		case "GET /v2/playlists/p7/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e73"}}]}`)
		case "DELETE /v2/playlists/p7/relationships/items":
			sends.Add(1)
			w.WriteHeader(429)
		default:
			t.Error(r.Method, r.URL)
		}
	}, "playlists.read", "playlists.write")
	id := reportPreview(t, rt)
	cmd := fixtureCommand(t, rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now(), "proposal", "approve", id, "--json")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	defer writer.Close()
	cmd.Stdout = writer
	var diag bytes.Buffer
	cmd.Stderr = &diag
	cmd.Run()
	if cmd.ProcessState.ExitCode() != 7 || sends.Load() != 1 || !strings.Contains(diag.String(), id) {
		t.Fatal(cmd.ProcessState, diag.String())
	}
	shown, _ := reportCommand(t, rt, 0, "proposal show "+id)
	if !strings.Contains(shown, `"failed":[1]`) {
		t.Fatal(shown)
	}
}
