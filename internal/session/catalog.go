package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

var ErrIssuer = errors.New("Catalog authorization failed.")

// Catalog binds an app-only client to the API origin. The caller supplies
// the effective country on endpoints supporting countryCode.
func Catalog(ctx context.Context, p Settings, ring Keyring, base *http.Client, origin, tokenURL string, now func() time.Time) (*http.Client, string, error) {
	app, err := LoadApp(ctx, p)
	if err != nil {
		return nil, "", err
	}
	country, err := p.AccountCountry(ctx)
	if err != nil {
		return nil, "", err
	}
	if country == "" {
		country = app.Country
	}
	if !validCountry(country) {
		return nil, "", ErrSetup
	}
	secret, err := ring.Get(AppService, app.ClientID)
	if err != nil || secret == "" {
		return nil, "", ErrKeyring
	}
	api, err := url.Parse(origin)
	if err != nil || api.Host == "" || base == nil || base.Transport == nil || now == nil {
		return nil, "", ErrIssuer
	}
	client := *base
	client.Timeout = 30 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return ErrIssuer }
	issuer := client
	client.Transport = &catalogTransport{api: api, issuer: &issuer, now: now, config: clientcredentials.Config{
		ClientID: app.ClientID, ClientSecret: secret, TokenURL: tokenURL, AuthStyle: oauth2.AuthStyleInHeader,
	}}
	return &client, country, nil
}

type catalogTransport struct {
	api    *url.URL
	issuer *http.Client
	now    func() time.Time
	config clientcredentials.Config
	mu     sync.Mutex
	token  string
	expiry time.Time
}

func (t *catalogTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.URL.Scheme != t.api.Scheme || r.URL.Host != t.api.Host || r.URL.User != nil || r.Host != "" && r.Host != t.api.Host {
		return nil, ErrIssuer
	}
	token, err := t.accessToken(r.Context())
	if err != nil {
		return nil, err
	}
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+token)
	return t.issuer.Transport.RoundTrip(req)
}

func (t *catalogTransport) accessToken(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if now.Before(t.expiry) {
		return t.token, nil
	}
	token, err := t.config.Token(context.WithValue(ctx, oauth2.HTTPClient, t.issuer))
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var failure *oauth2.RetrieveError
		if errors.As(err, &failure) && (failure.Response.StatusCode == 400 || failure.Response.StatusCode == 401 || failure.Response.StatusCode == 403) {
			return "", ErrCredentials
		}
		return "", ErrIssuer
	}
	if !strings.EqualFold(token.Type(), "Bearer") || strings.ContainsAny(token.AccessToken, "\r\n") {
		return "", ErrIssuer
	}
	// Base expiry on the injected clock. An unspecified lifetime permits
	// this request only.
	if raw := token.Extra("expires_in"); raw != nil {
		seconds, err := strconv.ParseUint(fmt.Sprint(raw), 10, 32)
		if err != nil || seconds == 0 {
			return "", ErrIssuer
		}
		t.token = token.AccessToken
		t.expiry = now.Add(time.Duration(seconds) * time.Second)
	}
	return token.AccessToken, nil
}
