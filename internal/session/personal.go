package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"tidal-cli/internal/music"
)

type Profile interface {
	LogoutCleanup(context.Context) (string, string, error)
	FinishLogout(context.Context, string, string) error
	Settings
	Session(context.Context) (string, string, []string, error)
	SaveSession(context.Context, string, string, []string) error
}

// Personal and its clients are valid only while the caller holds Profile.
type Personal struct {
	Profile                    Profile
	Ring                       Keyring
	HTTP                       *http.Client
	BaseURL, TokenURL, AuthURL string
	Now                        func() time.Time
}

type Identity struct {
	AccountID     music.AccountID
	Name, Country string
	Grants        []string
}

func UserService(clientID string) string { return "tidal-cli/user/" + clientID }

func union(groups ...[]string) ([]string, error) {
	grants := []string{"user.read"}
	for _, group := range groups {
		for _, g := range group {
			switch g {
			case "user.read", "playlists.read", "playlists.write", "collection.read", "collection.write", "recommendations.read":
				if !slices.Contains(grants, g) {
					grants = append(grants, g)
				}
			default:
				return nil, ErrAccess
			}
		}
	}
	return grants, nil
}

func (s *Personal) config(app App) oauth2.Config {
	// Public client. InParams disables auth-style probing and its second POST.
	return oauth2.Config{ClientID: app.ClientID, RedirectURL: app.Redirect, Endpoint: oauth2.Endpoint{AuthURL: s.AuthURL, TokenURL: s.TokenURL, AuthStyle: oauth2.AuthStyleInParams}}
}

func (s *Personal) client() *http.Client {
	c := *s.HTTP
	c.Timeout = 30 * time.Second
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return ErrPersonal }
	return &c
}

func (s *Personal) oauthContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.client())
}

func issuerError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var failure *oauth2.RetrieveError
	if errors.As(err, &failure) && failure.ErrorCode == "invalid_grant" {
		return ErrSignIn
	}
	return ErrPersonal
}

func (s *Personal) check(ctx context.Context, t *oauth2.Token, id string, prior []string) (Identity, error) {
	if !strings.EqualFold(t.Type(), "Bearer") || strings.ContainsAny(t.AccessToken, "\r\n") {
		return Identity{}, ErrPersonal
	}
	grants := prior
	if scope := t.Extra("scope"); scope != nil {
		raw, ok := scope.(string)
		if !ok {
			return Identity{}, ErrAccess
		}
		grants = strings.Fields(raw)
	}
	if !slices.Contains(grants, "user.read") {
		return Identity{}, &changedAccess{ErrAccess, "grants", prior, grants}
	}
	grants, err := union(grants)
	if err != nil {
		return Identity{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", s.BaseURL+"/v2/users/me", nil)
	if err != nil {
		return Identity{}, ErrPersonal
	}
	req.Header.Set("Accept", "application/vnd.api+json")
	t.SetAuthHeader(req)
	res, err := s.client().Do(req)
	if err != nil {
		return Identity{}, issuerError(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return Identity{}, ErrAccess
	}
	var response struct {
		Data struct {
			ID, Type   string
			Attributes struct{ Country, Username string }
		}
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || len(body) >= 1<<20 || res.StatusCode != 200 || json.Unmarshal(body, &response) != nil {
		return Identity{}, ErrPersonal
	}
	data := response.Data
	if data.Type != "users" || data.ID == "" || data.Attributes.Username == "" || !validCountry(data.Attributes.Country) {
		return Identity{}, ErrPersonal
	}
	if id != "" && data.ID != id {
		return Identity{}, &changedAccess{ErrIdentity, "accountId", id, data.ID}
	}
	return Identity{music.AccountID(data.ID), data.Attributes.Username, data.Attributes.Country, grants}, nil
}

func (me Identity) require(required []string) error {
	for _, scope := range required {
		if !slices.Contains(me.Grants, scope) {
			return ErrAccess
		}
	}
	return nil
}

func (s *Personal) Current(ctx context.Context) (Identity, error) {
	id, _, _, err := s.Profile.Session(ctx)
	if err != nil || id == "" {
		return Identity{}, err
	}
	_, me, err := s.Require(ctx)
	return me, err
}

// Require checks the union before giving readers a client. A write needs
// the matching read grant too. Target rights still come from the API.
func (s *Personal) Require(ctx context.Context, required ...string) (*http.Client, Identity, error) {
	id, _, _, err := s.Profile.Session(ctx)
	if err != nil {
		return nil, Identity{}, err
	}
	if id == "" {
		return nil, Identity{}, ErrSignIn
	}
	app, err := LoadApp(ctx, s.Profile)
	if err != nil {
		return nil, Identity{}, err
	}
	grants, err := union(required)
	if err != nil {
		return nil, Identity{}, err
	}
	for _, g := range required {
		if prefix, ok := strings.CutSuffix(g, ".write"); ok {
			grants = append(grants, prefix+".read")
		}
	}
	origin, err := url.Parse(s.BaseURL)
	if err != nil || origin.Host == "" || s.HTTP == nil || s.HTTP.Transport == nil || s.Now == nil {
		return nil, Identity{}, ErrPersonal
	}
	tr := &personalTransport{s: s, origin: origin, app: app, id: id, required: grants}
	if err := tr.refresh(ctx); err != nil {
		return nil, Identity{}, err
	}
	client := s.client()
	client.Transport = tr
	return client, tr.me, nil
}

type personalTransport struct {
	s        *Personal
	origin   *url.URL
	app      App
	id       string
	required []string
	mu       sync.Mutex
	token    string
	expiry   time.Time
	me       Identity
}

func (tr *personalTransport) refresh(ctx context.Context) error {
	s := tr.s
	id, country, prior, err := s.Profile.Session(ctx)
	if err != nil {
		return err
	}
	if id != tr.id {
		return ErrIdentity
	}
	service := UserService(tr.app.ClientID)
	previous, err := s.Ring.Get(service, id)
	if errors.Is(err, os.ErrNotExist) {
		return ErrSignIn
	}
	if err != nil || previous == "" {
		return ErrKeyring
	}
	cfg := s.config(tr.app)
	now := s.Now()
	t, err := cfg.TokenSource(s.oauthContext(ctx), &oauth2.Token{RefreshToken: previous}).Token()
	if err != nil {
		return issuerError(ctx, err)
	}
	// A later refresh may omit scope. Persist losses before exposing a
	// rotated token, even if identity verification subsequently fails.
	// Only a verified identity may expand the saved grants.
	if scope := t.Extra("scope"); scope != nil {
		raw, _ := scope.(string)
		reported := strings.Fields(raw)
		retained := slices.DeleteFunc(slices.Clone(prior), func(grant string) bool {
			return !slices.Contains(reported, grant)
		})
		if len(retained) < len(prior) {
			if err := s.Profile.SaveSession(context.WithoutCancel(ctx), id, country, retained); err != nil {
				return err
			}
		}
	}
	if t.RefreshToken != "" && t.RefreshToken != previous && s.Ring.Set(service, id, t.RefreshToken) != nil {
		return ErrKeyring
	}
	me, err := s.check(ctx, t, id, prior)
	if err != nil {
		return err
	}
	if tr.me.Country != "" && tr.me.Country != me.Country {
		return &changedAccess{ErrIdentity, "country", tr.me.Country, me.Country}
	}
	seconds, err := strconv.ParseUint(fmt.Sprint(t.Extra("expires_in")), 10, 32)
	if err != nil || seconds == 0 || !s.Now().Before(now.Add(time.Duration(seconds)*time.Second)) {
		return ErrPersonal
	}
	if err := s.Profile.SaveSession(ctx, id, me.Country, me.Grants); err != nil {
		return err
	}
	// Preserve reduced grants even when this operation is denied. A
	// subsequent refresh may omit scope when the grant is unchanged.
	if err := me.require(tr.required); err != nil {
		return err
	}
	tr.me, tr.token, tr.expiry = me, t.AccessToken, now.Add(time.Duration(seconds)*time.Second)
	return nil
}

func (tr *personalTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "GET" || r.URL.Scheme != tr.origin.Scheme || r.URL.Host != tr.origin.Host || r.URL.User != nil || r.Host != "" && r.Host != tr.origin.Host || !strings.HasPrefix(r.URL.Path, "/v2/") {
		return nil, ErrAccess
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if !tr.s.Now().Before(tr.expiry) {
		if err := tr.refresh(r.Context()); err != nil {
			return nil, err
		}
	}
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+tr.token)
	return tr.s.HTTP.Transport.RoundTrip(req)
}

// changedAccess reports affirmative evidence only. A failed token exchange
// or an unexplained HTTP denial cannot establish a change.
type changedAccess struct {
	cause              error
	field              string
	expected, observed any
}

func (e *changedAccess) Error() string                  { return e.cause.Error() }
func (e *changedAccess) Unwrap() error                  { return e.cause }
func (e *changedAccess) Difference() (string, any, any) { return e.field, e.expected, e.observed }

func (s *Personal) LocalGrant(clientID string, id music.AccountID) error {
	v, err := s.Ring.Get(UserService(clientID), string(id))
	if errors.Is(err, os.ErrNotExist) {
		return ErrSignIn
	}
	if err != nil || v == "" {
		return ErrKeyring
	}
	return nil
}

// ForApproval keeps the signer separate from the read-only client. Only
// the approval wiring needs it. Review checks for changes in effective grants.
func (s *Personal) ForApproval(ctx context.Context) (*http.Client, Identity, func(*http.Request, string) error, error) {
	client, me, err := s.Require(ctx)
	if err != nil {
		return nil, Identity{}, nil, err
	}
	return client, me, client.Transport.(*personalTransport).signWrite, nil
}

// signWrite uses only the already checked session. Never refresh or contact
// the issuer between live precondition checks and dispatch.
func (tr *personalTransport) signWrite(r *http.Request, grant string) error {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if r.URL.Scheme != tr.origin.Scheme || r.URL.Host != tr.origin.Host || r.Host != tr.origin.Host || r.URL.User != nil || !strings.HasPrefix(r.URL.Path, "/v2/") ||
		(grant != "playlists.write" && grant != "collection.write") || tr.me.require([]string{grant, strings.TrimSuffix(grant, ".write") + ".read"}) != nil ||
		tr.token == "" || !tr.s.Now().Before(tr.expiry) {
		return ErrAccess
	}
	r.Header.Set("Authorization", "Bearer "+tr.token)
	return nil
}
