package session

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"golang.org/x/oauth2"
)

var (
	ErrCallback = errors.New("Register the loopback callback and configure it with tidal auth setup --redirect.")
	ErrLogin    = errors.New("Authorization failed or timed out. Run tidal auth login again.")
	ErrIdentity = errors.New("Account mismatch. Use the previous account or run tidal auth logout first.")
	ErrAccess   = errors.New("Check permissions and run tidal auth login --access with the required grants.")
	ErrSignIn   = errors.New("Sign in with tidal auth login.")
	ErrPersonal = errors.New("Could not verify TIDAL access. Check the service and app configuration.")
)

type Browser func(context.Context, string) error

func callback(ctx context.Context, cfg oauth2.Config, open Browser) (string, string, error) {
	redirect, err := url.Parse(cfg.RedirectURL)
	if err != nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" || redirect.Port() == "" || open == nil {
		return "", "", ErrCallback
	}
	listener, err := net.Listen("tcp4", redirect.Host)
	if err != nil {
		return "", "", ErrCallback
	}
	defer listener.Close()

	state, verifier := rand.Text(), oauth2.GenerateVerifier()
	result := make(chan string, 1)
	server := http.Server{ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != "GET" || r.Host != redirect.Host || r.URL.EscapedPath() != redirect.EscapedPath() {
			http.NotFound(w, r)
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		var code string
		if err == nil && len(q["state"]) == 1 && q.Get("state") == state && !q.Has("error") && len(q["code"]) == 1 {
			code = q.Get("code")
		}
		if code == "" {
			w.WriteHeader(http.StatusBadRequest)
		}
		io.WriteString(w, "Return to the terminal to check sign-in.")
		http.NewResponseController(w).Flush()
		select {
		case result <- code:
		default:
		}
	})
	defer server.Close()
	go func() {
		if err := server.Serve(listener); err != http.ErrServerClosed {
			select {
			case result <- "":
			default:
			}
		}
	}()
	if err := open(ctx, cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", "", ctx.Err()
		}
		return "", "", ErrLogin
	}
	select {
	case code := <-result:
		if code != "" {
			return code, verifier, nil
		}
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", "", ctx.Err()
		}
	}
	return "", "", ErrLogin
}

func (s *Personal) SignIn(ctx context.Context, open Browser, access ...string) (Identity, error) {
	if _, id, err := s.Profile.LogoutCleanup(ctx); err != nil {
		return Identity{}, err
	} else if id != "" {
		return Identity{}, ErrCleanup
	}
	app, err := LoadApp(ctx, s.Profile)
	if err != nil {
		return Identity{}, err
	}
	if app.Redirect == "" {
		return Identity{}, ErrCallback
	}
	id, _, old, err := s.Profile.Session(ctx)
	if err != nil {
		return Identity{}, err
	}
	scopes, err := union(old, access)
	if err != nil {
		return Identity{}, err
	}
	cfg := s.config(app)
	cfg.Scopes = scopes
	if s.HTTP == nil || s.HTTP.Transport == nil || cfg.Endpoint.AuthURL == "" || cfg.Endpoint.TokenURL == "" {
		return Identity{}, ErrPersonal
	}
	wait, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	code, verifier, err := callback(wait, cfg, open)
	if err != nil {
		return Identity{}, err
	}
	token, err := cfg.Exchange(s.oauthContext(ctx), code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Identity{}, issuerError(ctx, err)
	}
	if token.RefreshToken == "" {
		return Identity{}, ErrLogin
	}
	me, err := s.check(ctx, token, id, nil)
	if err != nil {
		return Identity{}, err
	}
	if err := me.require(scopes); err != nil {
		return Identity{}, err
	}
	service, user := UserService(app.ClientID), string(me.AccountID)
	previous, err := s.Ring.Get(service, user)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Identity{}, ErrKeyring
	}
	if err := ctx.Err(); err != nil {
		return Identity{}, err
	}
	if s.Ring.Set(service, user, token.RefreshToken) != nil {
		return Identity{}, ErrKeyring
	}
	if err := s.Profile.SaveSession(ctx, user, me.Country, me.Grants); err != nil {
		// Compensate if cancellation or a storage failure prevented publication.
		if previous != "" {
			if s.Ring.Set(service, user, previous) != nil {
				return Identity{}, ErrKeyring
			}
		} else if s.Ring.Delete(service, user) != nil {
			return Identity{}, ErrKeyring
		}
		return Identity{}, err
	}
	return me, nil
}
