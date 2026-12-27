package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

func noDisclosure(t *testing.T, out string) {
	t.Helper()
	for _, private := range []string{"synthetic-", "code_verifier", "access_token", "refresh_token"} {
		if strings.Contains(out, private) {
			t.Fatal("credential disclosure")
		}
	}
}

func TestK01K14LoginSmoke(t *testing.T) {
	var mu sync.Mutex
	var q url.Values
	var mode, redirect, expected string
	var exchanges int
	rt := setupRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/authorize":
			prev := q
			q = r.URL.Query()
			if r.Method != "GET" || q.Get("scope") != expected || q.Get("redirect_uri") != redirect || prev.Get("state") == q.Get("state") || prev.Get("code_challenge") == q.Get("code_challenge") {
				t.Error("authorization request mismatch")
			}
			state := q.Get("state")
			if mode == "state" {
				state = "wrong"
			}
			http.Redirect(w, r, redirect+"?code=synthetic-code&state="+state, 302)
		case "/v1/oauth2/token":
			exchanges++
			if r.Method != "POST" || r.ParseForm() != nil || r.PostForm.Get("grant_type") != "authorization_code" || !verifyCode(q, r.PostForm) {
				t.Error("invalid exchange")
			}
			scope := expected
			if mode == "lost" {
				scope = "user.read collection.read"
			}
			if mode == "internal" {
				scope += " r_usr"
			}
			if mode == "development" {
				// The helper's ten scopes include every requested grant plus unsupported access.
				scope = "user.read playlists.read collection.read recommendations.read playlists.write collection.write entitlements.read playback search.read search.write"
			}
			fmt.Fprintf(w, `{"scope":%q,"access_token":"synthetic-access","refresh_token":"synthetic-%s"}`, scope, mode)
		case "/v2/users/me":
			if mode == "development" {
				t.Error("unsupported scopes reached identity lookup")
			}
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer synthetic-access" {
				t.Error("wrong bearer")
			}
			id := "u1"
			if mode == "changed" {
				id = "u2"
			}
			fmt.Fprintf(w, `{"data":{"id":%q,"type":"users","attributes":{"country":"MX","username":"Demo"}}}`, id)
		default:
			t.Error("unexpected request")
			w.WriteHeader(404)
		}
	})
	app := fixtureApp(t, rt)
	master, slave := terminals(t)
	streams := cli.Streams{In: slave, Out: slave, Err: slave}
	for _, step := range []string{"first", "state", "changed", "lost", "internal", "development", "expanded"} {
		mu.Lock()
		mode, redirect, expected = step, app.Redirect, "user.read playlists.read"
		access := "playlists.read"
		if step != "first" {
			access = "collection.read"
			expected += " collection.read"
		}
		mu.Unlock()
		want, stored := 3, "synthetic-first"
		if step == "first" || step == "expanded" {
			want = 0
			stored = "synthetic-" + step
		}
		code := run(t.Context(), rt, streams, []string{"auth", "login", "--access", access})
		out := readTerminal(t, master)
		if !strings.Contains(out, "Demo") && !strings.Contains(out, "error[") {
			out += readTerminal(t, master)
		}
		noDisclosure(t, out)
		if code != want || code == 0 && !strings.Contains(out, "Demo") {
			t.Fatalf("%s exit %d %s", step, code, out)
		}
		if step == "development" && !strings.Contains(out, session.ErrAccess.Error()) {
			t.Fatal("missing scope rejection guidance")
		}
		grant, err := rt.Secrets.Get(session.UserService("demo"), "u1")
		if err != nil || grant != stored {
			t.Fatal("unexpected stored refresh grant")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if exchanges != 6 {
		t.Error("unexpected exchange count")
	}
}

func TestK01Suppressed(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	_, slave := terminals(t)
	for _, flag := range []string{"--json", "--no-prompt", ""} {
		streams := cli.Streams{In: slave, Out: slave, Err: slave}
		if flag == "" {
			streams.Out = io.Discard
		}
		if got := run(t.Context(), rt, streams, strings.Fields("auth login "+flag)); got != 3 {
			t.Error(got)
		}
	}
}

func TestSignedOutStatusText(t *testing.T) {
	rt := setupRuntime(t, noService(t))
	var out, diag bytes.Buffer
	code := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, []string{"auth", "status"})
	if code != 0 || out.String() != "You're not logged in to TIDAL.\n" || diag.Len() != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), diag.String())
	}
}

func TestK02K03StatusSmoke(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	var refresh atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/oauth2/token":
			n := refresh.Add(1)
			if r.Method != "POST" || r.ParseForm() != nil || len(r.PostForm) != 3 || r.PostForm.Get("client_id") != "demo" || r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != fmt.Sprintf("synthetic-%d", min(n, 2)) || r.Header.Get("Authorization") != "" {
				t.Error("wrong first refresh form")
			}
			switch n {
			case 1:
				fmt.Fprint(w, `{"access_token":"synthetic-access","expires_in":30,"refresh_token":"synthetic-2","scope":"user.read playlists.read"}`)
			case 2:
				fmt.Fprint(w, `{"access_token":"synthetic-access","expires_in":30}`)
			case 3:
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"invalid_grant","error_description":"synthetic-error"}`)
			default:
				t.Error("automatic retry")
				w.WriteHeader(500)
			}
		case "/v2/users/me":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer synthetic-access" {
				t.Error("wrong bearer")
			}
			fmt.Fprint(w, `{"data":{"type":"users","id":"u1","attributes":{"username":"Demo","country":"MX"}}}`)
		default:
			t.Error("unexpected request")
			w.WriteHeader(404)
		}
	}))
	defer service.Close()
	now := time.Unix(100, 0)
	status := func(want int) string {
		cmd := fixtureCommand(t, dir, service, now, "auth", "status", "--json")
		var diag bytes.Buffer
		cmd.Stderr = &diag
		out, err := cmd.Output()
		noDisclosure(t, string(out)+diag.String())
		var exit *exec.ExitError
		if want == 0 {
			if err != nil || diag.Len() != 0 {
				t.Fatal(err, diag.String())
			}
		} else if !errors.As(err, &exit) || exit.ExitCode() != want || len(out) != 0 || !strings.Contains(diag.String(), "tidal auth login") {
			t.Fatal("expected sign-in guidance")
		}
		return string(out)
	}
	if got := status(0); got != `{"status":"ok","kind":"session","data":[{"accountId":null,"grants":[],"name":null,"region":null,"signedIn":false}]}`+"\n" {
		t.Fatal(got)
	}
	rt, err := fixtureRuntime(dir, service.URL, now)
	if err != nil {
		t.Fatal(err)
	}
	fixtureApp(t, rt)
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SaveSession(t.Context(), "u1", "MX", []string{"user.read"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Secrets.Set(session.UserService("demo"), "u1", "synthetic-1"); err != nil {
		t.Fatal(err)
	}
	p.Close()
	for range 2 {
		if got := status(0); got != `{"status":"ok","kind":"session","data":[{"accountId":"u1","grants":["user.read","playlists.read"],"name":"Demo","region":"MX","signedIn":true}]}`+"\n" {
			t.Fatal(got)
		}
	}
	status(3)
	if refresh.Load() != 3 {
		t.Fatal("unexpected token count")
	}
}

type withoutClientID struct{ http.RoundTripper }

func (c withoutClientID) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.ParseForm() != nil || r.PostForm.Get("client_id") != "demo" {
		return nil, errors.New("unexpected form")
	}
	r.PostForm.Del("client_id")
	body := r.PostForm.Encode()
	r.Body = io.NopCloser(strings.NewReader(body))
	r.ContentLength = int64(len(body))
	return c.RoundTripper.RoundTrip(r)
}

func TestK02InvalidRequest(t *testing.T) {
	var calls atomic.Int32
	rt := setupRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/oauth2/token" || r.ParseForm() != nil || r.PostForm.Has("client_id") {
			t.Error("negative control must omit client ID")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":"invalid_request","error_description":"synthetic-error"}`)
	})
	fixtureApp(t, rt)
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SaveSession(t.Context(), "u1", "MX", []string{"user.read"}); err != nil {
		t.Fatal(err)
	}
	p.Close()
	key := session.UserService("demo")
	if err := rt.Secrets.Set(key, "u1", "synthetic-refresh"); err != nil {
		t.Fatal(err)
	}
	rt.HTTP.Transport = withoutClientID{rt.HTTP.Transport}
	var out, diag bytes.Buffer
	code := run(t.Context(), rt, cli.Streams{In: unreadable{}, Out: &out, Err: &diag}, []string{"auth", "status", "--json"})
	noDisclosure(t, out.String()+diag.String())
	grant, err := rt.Secrets.Get(key, "u1")
	if code != 1 || out.Len() != 0 || calls.Load() != 1 || strings.Contains(diag.String(), "auth login") || err != nil || grant != "synthetic-refresh" {
		t.Error("misclassified invalid_request")
	}
}

func TestK02OwnedExpiry(t *testing.T) {
	var reads atomic.Int32
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/playlists" || r.URL.Query().Get("filter[owners.id]") != "me" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
			t.Error("wrong owned request")
		}
		if reads.Add(1) == 2 {
			w.WriteHeader(403)
		}
	}, "playlists.read")
	ctx := t.Context()
	p, err := store.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	now := rt.Now()
	rt.Now = func() time.Time { return now }
	if _, _, err := personal(ctx, rt, p, "playlists.read", "collection.read"); err == nil {
		t.Error("missing union allowed")
	}
	if _, _, err := personal(ctx, rt, p, "r_usr"); err == nil {
		t.Error("internal grant allowed")
	}
	c, me, err := personal(ctx, rt, p, "playlists.read")
	if err != nil || me.Country != "MX" {
		t.Fatal(err)
	}
	read := func(ctx context.Context, want int) {
		req, _ := http.NewRequestWithContext(ctx, "GET", rt.BaseURL+"/v2/playlists?filter%5Bowners.id%5D=me", nil)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatal(resp.StatusCode)
		}
	}
	if _, err := c.Get("https://invalid.example/v2/playlists"); !errors.Is(err, session.ErrAccess) {
		t.Fatal("off-origin request accepted")
	}
	if _, err := c.Post(rt.BaseURL+"/v2/playlists", "application/json", nil); !errors.Is(err, session.ErrAccess) {
		t.Fatal("write accepted")
	}
	if _, country, err := catalog(ctx, rt, p); err != nil || country != "MX" {
		t.Error("wrong signed-in catalog region")
	}
	read(ctx, 200)
	now = now.Add(time.Hour)
	read(ctx, 403)
	if err := rt.Secrets.Delete(session.UserService("demo"), "u1"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if _, err := c.Get(rt.BaseURL + "/v2/playlists"); !errors.Is(err, session.ErrSignIn) || reads.Load() != 2 {
		t.Fatal("expired access reused")
	}
}

func TestK02ReducedGrantPersists(t *testing.T) {
	var requests atomic.Int32
	rt := setupRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/oauth2/token":
			if requests.Add(1) == 1 {
				fmt.Fprint(w, `{"access_token":"synthetic-access","expires_in":3600,"scope":"user.read"}`)
			} else {
				fmt.Fprint(w, `{"access_token":"synthetic-access","expires_in":3600}`)
			}
		case "/v2/users/me":
			fmt.Fprint(w, `{"data":{"type":"users","id":"u1","attributes":{"country":"MX","username":"Demo"}}}`)
		default:
			t.Error("unexpected request")
			w.WriteHeader(404)
		}
	})
	fixtureApp(t, rt)
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.SaveSession(t.Context(), "u1", "MX", []string{"user.read", "playlists.read"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Secrets.Set(session.UserService("demo"), "u1", "synthetic-refresh"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, _, err := account(rt, p).Require(t.Context(), "playlists.read"); !errors.Is(err, session.ErrAccess) {
			t.Fatal("lost grant restored")
		}
	}
}

func TestRotationBeforeFailedIdentity(t *testing.T) {
	for _, scope := range []string{"user.read playlists.read collection.write", "playlists.read", ""} {
		t.Run(scope, func(t *testing.T) {
			var refresh atomic.Int32
			rt := setupRuntime(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v1/oauth2/token":
					if refresh.Add(1) == 1 {
						fmt.Fprintf(w, `{"access_token":"synthetic-access","refresh_token":"synthetic-new","expires_in":3600,"scope":%q}`, scope)
					} else {
						if r.FormValue("refresh_token") != "synthetic-new" {
							t.Error("rotation lost")
						}
						fmt.Fprint(w, `{"access_token":"synthetic-access","expires_in":3600}`)
					}
				case "/v2/users/me":
					if refresh.Load() == 1 {
						w.WriteHeader(503)
						return
					}
					fmt.Fprint(w, `{"data":{"type":"users","id":"u1","attributes":{"country":"MX","username":"Demo"}}}`)
				default:
					t.Error("unexpected request")
				}
			})
			fixtureApp(t, rt)
			ctx := t.Context()
			p, err := store.Open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if err := p.SaveSession(ctx, "u1", "MX", []string{"user.read", "playlists.read", "playlists.write"}); err != nil {
				t.Fatal(err)
			}
			if err := rt.Secrets.Set(session.UserService("demo"), "u1", "synthetic-old"); err != nil {
				t.Fatal(err)
			}
			user := account(rt, p)
			if _, _, _, err := user.ForApproval(ctx); err == nil {
				t.Fatal("identity accepted")
			}
			_, me, sign, err := user.ForApproval(ctx)
			if !strings.Contains(scope, "user.read") {
				if !errors.Is(err, session.ErrAccess) || sign != nil {
					t.Fatal(err)
				}
				return
			}
			if err != nil || strings.Join(me.Grants, " ") != "user.read playlists.read" {
				t.Fatal(me, err)
			}
			req, _ := http.NewRequest("DELETE", rt.BaseURL+"/v2/playlists/p7", nil)
			if !errors.Is(sign(req, "playlists.write"), session.ErrAccess) || req.Header.Get("Authorization") != "" {
				t.Fatal("signed after grant loss")
			}
		})
	}
}
