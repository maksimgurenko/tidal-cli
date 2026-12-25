package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"tidal-cli/internal/cli"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

func init() {
	register("auth login", auth)
	register("auth status", auth)
}

func account(rt *runtime, p *store.Profile) *session.Personal {
	return &session.Personal{Profile: p, Ring: secrets(rt), HTTP: rt.HTTP, BaseURL: rt.BaseURL, TokenURL: rt.TokenURL, AuthURL: rt.AuthURL, Now: rt.Now}
}

// Keep p locked for the lifetime of the returned client.
func personal(ctx context.Context, rt *runtime, p *store.Profile, scopes ...string) (*http.Client, session.Identity, error) {
	c, me, err := account(rt, p).Require(ctx, scopes...)
	return c, me, sessionError(err)
}

func auth(ctx context.Context, rt *runtime, in cli.Input) error {
	login := in.Path == "auth login"
	if login {
		if err := cli.RequireInteractive(in); err != nil {
			return err
		}
	}
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	s := account(rt, p)
	var me session.Identity
	if login {
		var scopes []string
		if in.Has("access") {
			scopes = strings.Split(in.Value("access"), ",")
		}
		me, err = s.SignIn(ctx, cli.LoginBrowser(in, rt.Browser), scopes...)
	} else {
		me, err = s.Current(ctx)
	}
	if err := errors.Join(err, p.Close()); err != nil {
		return sessionError(err)
	}
	return cli.DeliverSession(in, me)
}
