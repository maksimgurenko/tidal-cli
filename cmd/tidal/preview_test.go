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
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

type brokenPreview struct{ t *testing.T }

func (w brokenPreview) Write([]byte) (int, error) {
	p, err := store.Open(w.t.Context())
	if err != nil {
		w.t.Fatal("profile locked during output", err)
	}
	p.Close()
	return 0, io.ErrClosedPipe
}

func TestJ01J10RemovalPreview(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		hint string
	}{
		{"preview", 0, ""}, {"broken pipe", 1, "OUTPUT"}, {"partial", 1, "SERVICE"}, {"denied", 3, "ACCESS"}, {"disagreement", 5, "CONFLICT"}, {"missing grant", 3, "playlist duplicate"}, {"other owner", 3, "playlist duplicate"}, {"missing entry", 4, "IMPOSSIBLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			grants := []string{"playlists.read", "playlists.write"}
			if tc.name == "missing grant" {
				grants = grants[:1]
			}
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Cache-Control") != "no-cache, no-store" {
					t.Error("unexpected request", r.Method, r.URL)
				}
				n := reads.Add(1)
				switch r.URL.Path {
				case "/v2/playlists/p7":
					owner := "u1"
					if tc.name == "other owner" {
						owner = "u2"
					}
					fmt.Fprintf(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":%q}]}}}}`, owner)
				case "/v2/playlists/p7/relationships/items":
					if tc.name == "denied" {
						w.WriteHeader(403)
						return
					}
					if tc.name == "partial" && n == 4 {
						w.WriteHeader(503)
						return
					}
					last := "e73"
					if tc.name == "disagreement" && n == 4 || tc.name == "missing entry" {
						last = "changed"
					}
					fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e71"}},{"type":"tracks","id":"101","meta":{"itemId":%q}}]}`, last)
				default:
					t.Error(r.URL)
				}
			}, grants...)
			var out, diag bytes.Buffer
			streams := cli.Streams{Out: &out, Err: &diag}
			if tc.name == "broken pipe" {
				streams.Out = brokenPreview{t}
			}
			code := run(t.Context(), rt, streams, strings.Fields("playlist remove p7 --entry e73 --no-prompt --json"))
			if code != tc.code || !strings.Contains(diag.String(), tc.hint) {
				t.Fatal(code, diag.String(), out.String())
			}
			if code != 0 {
				if out.Len() > 0 {
					t.Fatal(out.String())
				}
				return
			}
			var result cli.Result
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Status != "preview" || len(result.Data) != 1 || reads.Load() != 4 {
				t.Fatal(err, out.String(), reads.Load())
			}
			p, err := store.Open(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			proposal, err := p.Load(t.Context(), review.Scope{ClientID: "demo", AccountID: "u1"}, result.Data[0]["id"].(string))
			if err != nil || proposal.Plan.Changes[0].EntryID != "e73" || proposal.Plan.After.Entries[0].ItemID != "e71" {
				t.Fatal(proposal, err)
			}
		})
	}
}
