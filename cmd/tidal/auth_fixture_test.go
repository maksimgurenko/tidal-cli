package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

// Follow exactly the fixture issuer's single code response to the registered
// callback. No redirect following, environmental browser or proxy.
func fixtureBrowser(base string) session.Browser {
	return func(ctx context.Context, target string) error {
		u, err := url.Parse(target)
		if err != nil || u.Scheme+"://"+u.Host != base || u.Path != "/authorize" {
			return errors.New("unexpected issuer")
		}
		redirect, err := url.Parse(u.Query().Get("redirect_uri"))
		if err != nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" || redirect.Port() == "" || redirect.User != nil {
			return errors.New("unexpected callback")
		}
		get := func(u *url.URL) (*http.Response, error) {
			c := &http.Client{Transport: localOnly{u.Host, &http.Transport{DisableKeepAlives: true}}, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
			if err != nil {
				return nil, err
			}
			return c.Do(req)
		}
		res, err := get(u)
		if err != nil {
			return err
		}
		res.Body.Close()
		dest, err := res.Location()
		if res.StatusCode != 302 || err != nil || dest.User != nil || dest.Scheme != redirect.Scheme || dest.Host != redirect.Host || dest.Path != redirect.Path {
			return errors.New("wrong authorization reply")
		}
		callback, err := get(dest)
		if err != nil {
			return err
		}
		callback.Body.Close()
		return nil
	}
}

func fixtureApp(t *testing.T, rt *runtime) session.App {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	app := session.App{ClientID: "demo", Country: "US", Redirect: "http://" + listener.Addr().String() + "/oauth/callback"}
	listener.Close()
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := session.Setup(t.Context(), p, rt.Secrets, app, fakeAppSecret); err != nil {
		t.Fatal(err)
	}
	return app
}

const fixtureUserToken = "synthetic-personal-token"

// personalFixture supplies a signed-in u1 in MX with app country US. Pass
// the API handler for reads after renewal and users/me.
func personalFixture(t *testing.T, api http.HandlerFunc, scopes ...string) *runtime {
	t.Helper()
	return countedPersonalFixture(t, api, new(sessionCounts), scopes...)
}

type sessionCounts struct {
	identity, refresh, app atomic.Int64
}

func countedPersonalFixture(t *testing.T, api http.HandlerFunc, counts *sessionCounts, scopes ...string) *runtime {
	t.Helper()
	var ledger wireLedger
	ready := make(chan struct{})
	rt := setupRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/oauth2/token":
			if r.Method != "POST" || r.ParseForm() != nil {
				t.Error("invalid token request")
				w.WriteHeader(400)
				return
			}
			if r.PostForm.Get("grant_type") == "client_credentials" {
				counts.app.Add(1)
				id, secret, ok := r.BasicAuth()
				if !ok || id != "demo" || secret != fakeAppSecret {
					t.Error("invalid app credentials")
					w.WriteHeader(401)
					return
				}
				fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600}`, fakeAppToken)
				return
			}
			counts.refresh.Add(1)
			if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "synthetic-refresh" || r.PostForm.Get("client_id") != "demo" {
				t.Error("invalid refresh")
				w.WriteHeader(400)
				return
			}
			fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600}`, fixtureUserToken)
		case "/v2/users/me":
			counts.identity.Add(1)
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
				t.Error("wrong identity token")
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, `{"data":{"type":"users","id":"u1","attributes":{"country":"MX","username":"Demo"}}}`)
		default:
			if r.Method != "GET" {
				<-ready
				if err := ledger.check(r); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
			}
			api(w, r)
		}
	})
	ledger.profile = rt.Profile
	close(ready)
	fixtureApp(t, rt)
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.SaveSession(t.Context(), "u1", "MX", append([]string{"user.read"}, scopes...)); err != nil {
		t.Fatal(err)
	}
	if err := rt.Secrets.Set(session.UserService("demo"), "u1", "synthetic-refresh"); err != nil {
		t.Fatal(err)
	}
	return rt
}

func verifyCode(q, form url.Values) bool {
	return q.Get("response_type") == "code" && q.Get("client_id") == "demo" && q.Get("state") != "" && q.Get("code_challenge_method") == "S256" && q.Get("code_challenge") == oauth2.S256ChallengeFromVerifier(form.Get("code_verifier")) && len(form.Get("code_verifier")) >= 43 && form.Get("redirect_uri") == q.Get("redirect_uri") && form.Get("code") == "synthetic-code" && form.Get("client_id") == "demo" && !form.Has("client_secret") && strings.Contains(q.Get("scope"), "user.read")
}
