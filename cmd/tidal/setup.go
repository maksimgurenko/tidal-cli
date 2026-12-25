package main

import (
	"context"
	"errors"
	"net/http"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

func init() { register("auth setup", setup) }

func secrets(rt *runtime) session.Keyring {
	if rt.Secrets != nil {
		return rt.Secrets
	}
	return session.SecretService{}
}

func sessionError(err error) error {
	for _, kind := range []error{session.ErrCallback, session.ErrLogin, session.ErrIdentity, session.ErrSignIn, session.ErrAccess} {
		if errors.Is(err, kind) {
			return cli.Fail(3, "AUTH", kind.Error())
		}
	}
	switch {
	case errors.Is(err, session.ErrPersonal):
		return cli.Fail(1, "AUTH_SERVICE", session.ErrPersonal.Error())
	case errors.Is(err, store.ErrBusy):
		return cli.Fail(1, "BUSY", "Local profile is in use.")
	case errors.Is(err, session.ErrSetup):
		return cli.Fail(3, "SETUP", session.ErrSetup.Error())
	case errors.Is(err, session.ErrSignedIn):
		return cli.Fail(3, "SIGNED_IN", session.ErrSignedIn.Error())
	case errors.Is(err, session.ErrCleanup):
		return cli.Fail(3, "KEYRING", session.ErrCleanup.Error())
	case errors.Is(err, session.ErrKeyring):
		return cli.Fail(3, "KEYRING", session.ErrKeyring.Error())
	case errors.Is(err, session.ErrCredentials):
		return cli.Fail(3, "CREDENTIALS", session.ErrCredentials.Error())
	default:
		return err
	}
}

func setup(ctx context.Context, rt *runtime, in cli.Input) error {
	secret, err := cli.ReadAppSecret(ctx, in)
	if err != nil {
		return err
	}
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	err = session.Setup(ctx, p, secrets(rt), cli.AppOptions(in), secret)
	if err := errors.Join(err, p.Close()); err != nil {
		return sessionError(err)
	}
	return cli.Configured(in)
}

func catalog(ctx context.Context, rt *runtime, p *store.Profile) (*http.Client, string, error) {
	c, country, err := session.Catalog(ctx, p, secrets(rt), rt.HTTP, rt.BaseURL, rt.TokenURL, rt.Now)
	return c, country, sessionError(err)
}
