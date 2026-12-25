package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

func TestJ05J12J16Approval(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		exit        int
	}{
		{"order", "stale", 5}, {"ownership", "stale", 5}, {"disagree", "stale", 5}, {"grant", "stale", 5},
		{"denied", "stopped", 3}, {"service", "stopped", 1}, {"cancel", "stopped", 130},
		{"missing", "pending", 3}, {"disabled", "pending", 1}, {"limit", "pending", 4}, {"expired", "expired", 4}, {"prefix", "pending", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := reads.Add(1)
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || r.Header.Get("Cache-Control") != "no-cache, no-store" {
					t.Error("unexpected request", r.Method, r.URL)
				}
				switch r.URL.Path {
				case "/v2/playlists/p7":
					owner := "u1"
					if n > 4 {
						switch tc.name {
						case "ownership":
							owner = "u2"
						case "denied":
							w.WriteHeader(403)
							return
						case "service":
							w.WriteHeader(503)
							return
						}
					}
					fmt.Fprintf(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":%q}]}}}}`, owner)
				case "/v2/playlists/p7/relationships/items":
					x, y := "e71", "e73"
					if n > 4 && tc.name == "order" || n == 8 && tc.name == "disagree" {
						x, y = y, x
					}
					fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":%q}},{"type":"tracks","id":"101","meta":{"itemId":%q}}]}`, x, y)
				default:
					t.Error(r.URL)
				}
			}, "playlists.read", "playlists.write")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var out, diag bytes.Buffer
			if code := run(ctx, rt, cli.Streams{Out: &out, Err: &diag}, strings.Fields("playlist remove p7 --entry e73 --no-prompt --json")); code != 0 {
				t.Fatal(code, diag.String())
			}
			var result cli.Result
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			id := result.Data[0]["id"].(string)
			p, err := store.Open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			input := id
			switch tc.name {
			case "missing":
				if err := rt.Secrets.Delete(session.UserService("demo"), "u1"); err != nil {
					t.Fatal(err)
				}
			case "grant":
				if err := p.SaveSession(ctx, "u1", "MX", []string{"user.read", "playlists.read"}); err != nil {
					t.Fatal(err)
				}
			case "expired":
				now := rt.Now()
				rt.Now = func() time.Time { return now.Add(30 * time.Minute) }
			case "disabled":
				delete(rt.Gates.Enabled, "playlist remove")
			case "limit":
				rt.Gates.MaxEntries = 1
			case "prefix":
				input = id[:12]
			}
			a := approval(rt, p)
			if tc.name == "cancel" {
				a.Live = func(context.Context) (review.Observation, error) { cancel(); return review.Observation{}, ctx.Err() }
			}
			r, err := review.Approve(ctx, a, input)
			if code := cli.Status(io.Discard, approvalError(r, err)); code != tc.exit {
				t.Fatal(code, err)
			}
			ctx = t.Context()
			scope, _ := p.ActiveScope(ctx)
			stored, err := p.Load(ctx, scope, id)
			if err != nil || stored.State != tc.state {
				t.Fatal(stored, err)
			}
			if tc.state == "pending" || tc.state == "expired" {
				if reads.Load() != 4 || stored.Progress != nil {
					t.Fatal(reads.Load(), stored.Progress)
				}
				return
			}
			if tc.state == "stale" && len(stored.Progress.Differences) == 0 {
				t.Fatal("absent difference")
			}
			if tc.name == "disagree" && reads.Load() != 8 {
				t.Fatal(reads.Load())
			}
			if _, err := review.Approve(ctx, a, id); !errors.Is(err, review.ErrUnusable) {
				t.Fatal(err)
			}
			if _, err := review.Resume(ctx, a, id); !errors.Is(err, review.ErrUnusable) {
				t.Fatal(err)
			}
		})
	}
}

func TestApprovalEligibility(t *testing.T) {
	var reads atomic.Int32
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v2/tracks/101" || r.URL.Query().Get("countryCode") != "MX" || r.Header.Get("Authorization") != "Bearer "+fakeAppToken || r.Header.Get("Cache-Control") != "no-cache, no-store" {
			t.Error("wrong routing", r.URL)
		}
		reads.Add(1)
		fmt.Fprint(w, `{"data":{"type":"tracks","id":"101","relationships":{"usageRules":{"data":{"type":"usageRules","id":"yes"}}}},"included":[{"type":"usageRules","id":"yes","attributes":{"countryCode":"MX","subscription":["STREAM"]}}]}`)
	}, "playlists.read", "playlists.write")
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	live, err := approval(rt, p).Live(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	track, err := live.Evidence.Eligibility(t.Context(), music.ResourceKey{Type: music.Tracks, ID: "101"})
	if err != nil || reads.Load() != 2 || track.Region != "MX" || track.Availability != music.Available {
		t.Fatal(err, track, reads.Load())
	}
}
