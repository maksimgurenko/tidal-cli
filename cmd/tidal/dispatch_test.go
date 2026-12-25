package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

type stepStore struct {
	*store.Profile
	scenario string
	after    func()
}

func (s stepStore) RecordStep(ctx context.Context, p review.Proposal, state string) error {
	if p.State == "checking" && s.scenario == "commit" || p.State == "in-flight" && (s.scenario == "response" || s.scenario == "cancel-fault") {
		return errors.New("injected write failure")
	}
	if s.scenario == "before" {
		panic("crash")
	}
	if err := s.Profile.RecordStep(ctx, p, state); err != nil {
		return err
	}
	if s.scenario == "after" {
		panic("crash")
	}
	if p.State == "checking" {
		s.after()
	}
	return nil
}

func (s stepStore) Checkpoint(ctx context.Context, p review.Proposal, state string) error {
	if s.scenario == "readback-commit" {
		return errors.New("failed checkpoint")
	}
	return s.Profile.Checkpoint(ctx, p, state)
}

func TestJ03J08K16Dispatch(t *testing.T) {
	for _, tc := range []struct {
		name, state   string
		sends, status int
	}{
		{"accepted", "verified", 1, 200}, {"lost", "verified", 1, 0}, {"mismatch", "unverified", 1, 200},
		{"refused", "failed", 1, 429}, {"conflict", "unverified", 1, 409}, {"readback-commit", "unverified", 1, 200}, {"redirect", "unverified", 1, 307}, {"drop", "unverified", 1, 0},
		{"commit", "stopped", 0, 0}, {"before", "stopped", 0, 0}, {"after", "unverified", 0, 0},
		{"expired", "expired", 0, 0}, {"cancel", "stopped", 0, 0}, {"cancel-fault", "unverified", 0, 0}, {"response", "unverified", 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sends atomic.Int32
			var profile *store.Profile
			var scope review.Scope
			var id string
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					switch r.URL.Path {
					case "/v2/playlists/p7":
						fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
					case "/v2/playlists/p7/relationships/items":
						if sends.Load() > 0 && (tc.name == "accepted" || tc.name == "lost" || tc.name == "readback-commit") {
							fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e71"}}]}`)
							return
						}
						fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e71"}},{"type":"tracks","id":"101","meta":{"itemId":"e73"}}]}`)
					default:
						t.Error(r.URL)
					}
					return
				}
				if sends.Add(1) != 1 || r.Method != "DELETE" || r.URL.Path != "/v2/playlists/p7/relationships/items" || r.URL.RawQuery != "" || r.Proto != "HTTP/1.1" || !r.Close || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || r.Header.Get("Content-Type") != "application/vnd.api+json" {
					t.Error("unexpected write", r.URL)
					w.WriteHeader(400)
					return
				}
				body, _ := io.ReadAll(r.Body)
				p, err := profile.Load(t.Context(), scope, id)
				if err != nil || p.State != "in-flight" || len(p.Progress.Attempts) != 1 {
					t.Error("missing journal", err)
					return
				}
				a := p.Progress.Attempts[0]
				if a.Status != 0 || a.At.IsZero() || !slices.Equal(a.Changes, []int{1}) || a.Key == "" || a.Key != r.Header.Get("Idempotency-Key") || a.Path != r.URL.Path || a.Query != r.URL.RawQuery || a.Method != r.Method || a.Body != string(body) || a.Body != `{"data":[{"id":"101","type":"tracks","meta":{"itemId":"e73"}}]}` {
					t.Error("wrong wire evidence")
				}
				switch tc.name {
				case "redirect":
					http.Redirect(w, r, "/redirected", 307)
				case "refused", "conflict":
					w.WriteHeader(tc.status)
				case "drop", "lost":
					conn, _, _ := w.(http.Hijacker).Hijack()
					conn.Close()
				default:
					fmt.Fprint(w, fixtureUserToken)
				}
			}, "playlists.read", "playlists.write")
			var out, diag bytes.Buffer
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if code := run(ctx, rt, cli.Streams{Out: &out, Err: &diag}, strings.Fields("playlist remove p7 --entry e73 --no-prompt --json")); code != 0 {
				t.Fatal(code, diag.String())
			}
			var result cli.Result
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			id = result.Data[0]["id"].(string)
			var err error
			profile, err = store.Open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			scope, err = profile.ActiveScope(ctx)
			if err != nil {
				t.Fatal(err)
			}
			a := approval(rt, profile)
			now := rt.Now()
			a.Now = func() time.Time { return now }
			a.Store = stepStore{profile, tc.name, func() {
				switch tc.name {
				case "expired":
					now = now.Add(time.Hour)
				case "cancel", "cancel-fault":
					cancel()
				}
			}}
			func() {
				defer profile.Close()
				if tc.name == "before" || tc.name == "after" {
					defer func() {
						if recover() != "crash" {
							t.Fatal("missed crash")
						}
					}()
				}
				p, err := review.Approve(ctx, a, id)
				if (err == nil) != (tc.state == "verified") {
					t.Fatal(p.State, err)
				}
				exit := cli.Status(io.Discard, approvalError(p, err))
				if tc.state == "failed" && exit != 7 || tc.state == "verified" && exit != 0 || tc.state == "unverified" && exit != 8 || tc.name == "cancel" && exit != 130 {
					t.Fatal(exit, err)
				}
			}()
			ctx = t.Context()
			db, err := store.Open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			p, err := db.Load(ctx, scope, id)
			if err != nil || p.State != tc.state || !p.Progress.Valid(1) {
				t.Fatal(p.State, err)
			}
			if (len(p.Progress.Unverified) == 1) != (tc.state == "unverified") || (len(p.Progress.Failed) == 1) != (tc.state == "failed") || (len(p.Progress.Verified) == 1) != (tc.state == "verified") {
				t.Fatal("wrong partition")
			}
			raw, _ := json.Marshal(p.Progress)
			if bytes.Contains(raw, []byte(fixtureUserToken)) || bytes.Contains(raw, []byte("synthetic-refresh")) {
				t.Fatal("credential in evidence")
			}
			if tc.name != "before" && tc.name != "commit" {
				if len(p.Progress.Attempts) != 1 || p.Progress.Attempts[0].Status != tc.status || p.Progress.Attempts[0].Unsent != (len(p.Progress.Pending) > 0) {
					t.Fatal("wrong outcome")
				}
			}
			a = approval(rt, db)
			if _, err := review.Approve(ctx, a, id); err == nil {
				t.Fatal("approved twice")
			}
			if _, err := review.Resume(ctx, a, id); err == nil {
				t.Fatal("retried attempt")
			}
			if n := int(sends.Load()); n != tc.sends {
				t.Fatal(n)
			}
		})
	}
}
