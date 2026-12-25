package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func TestJ08RetrySmoke(t *testing.T) {
	var sends atomic.Int32
	var visible atomic.Bool
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			if sends.Add(1) != 1 {
				t.Error("replay")
			}
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		switch r.URL.Path {
		case "/v2/playlists/p7":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		case "/v2/playlists/p7/relationships/items":
			if visible.Load() {
				fmt.Fprint(w, `{"data":[]}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e73"}}]}`)
		default:
			t.Error(r.URL)
		}
	}, "playlists.read", "playlists.write")
	id := reportPreview(t, rt)
	reportCommand(t, rt, 4, "proposal retry "+id)
	db, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p, err := review.Approve(t.Context(), approval(rt, db), id)
	if closeErr := db.Close(); closeErr != nil || !errors.Is(err, review.ErrUnverified) || p.State != "unverified" {
		t.Fatal(err, closeErr, p.State)
	}
	rt.Now = func() time.Time { return p.Deadline }
	reportCommand(t, rt, 4, "proposal retry "+id)
	reportCommand(t, rt, 0, "proposal show "+id)
	var out, diag bytes.Buffer
	if exit := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, []string{"proposal", "retry", id, "--json"}); exit != 8 || !strings.Contains(out.String(), `"unverified":[1]`) || !strings.Contains(diag.String(), "proposal show "+cli.Quote(id)) {
		t.Fatal(exit, out.String(), diag.String())
	}
	reportCommand(t, rt, 4, "proposal retry "+id)
	visible.Store(true)
	f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, p.Deadline.Add(time.Hour)}
	f.run(t, 0, "proposal", "show", id, "--json")
	result, _ := f.run(t, 0, "proposal", "retry", id, "--json")
	if !strings.Contains(result, `"verified":[1]`) || !strings.Contains(result, `"status":"verified"`) || sends.Load() != 1 {
		t.Fatal(result, sends.Load())
	}
	f.run(t, 4, "proposal", "retry", id, "--json")
}
