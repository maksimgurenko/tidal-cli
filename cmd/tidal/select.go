package main

import (
	"context"
	"errors"
	"slices"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() { register("select", selectTracks) }

func selectTracks(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	out, err := buildSelection(ctx, rt, p, in)
	if err = errors.Join(err, p.Close()); err != nil {
		return sessionError(err)
	}
	return in.Deliver(out)
}

func buildSelection(ctx context.Context, rt *runtime, p *store.Profile, in cli.Input) (cli.Result, error) {
	var accountID string
	named := in.Has("rules") || in.Has("save-rules")
	if named {
		id, _, _, err := p.Session(ctx)
		if err != nil {
			return cli.Result{}, err
		}
		if id == "" {
			return cli.Result{}, cli.Fail(3, "AUTH", "Sign in to save or rerun rules.")
		}
		accountID = id
		in, err = in.ResolveRules(ctx, p, id)
		if err != nil {
			return cli.Result{}, err
		}
		if err = rt.Gates.Check(in); err != nil {
			return cli.Result{}, err
		}
	}
	rules, err := in.SelectionRules()
	if err != nil {
		return cli.Result{}, err
	}
	var user library.Personal
	var grants []string
	if slices.Contains(in.Options["from"], "favorites") || slices.Contains(in.Options["exclude"], "favorites") {
		grants = []string{"collection.read"}
	}
	if named || len(grants) > 0 {
		user, err = personalLibrary(ctx, rt, p, grants...)
		if err != nil {
			return cli.Result{}, err
		}
	}
	client, country, err := catalog(ctx, rt, p)
	if err != nil {
		return cli.Result{}, err
	}
	app := tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
	readers := playlistReaders(rt, p, app, grants...)
	result, err := library.BuildSelection(ctx, readers, user, in.SelectionSources, rules)
	var failure *cli.Failure
	if errors.Is(err, context.Canceled) || errors.As(err, &failure) && (failure.Exit == 3 || failure.Code == "UNAVAILABLE") {
		return cli.Result{}, err
	}
	out, renderErr := in.SelectionResult(result, err)
	if renderErr != nil {
		return cli.Result{}, renderErr
	}
	var rate tidal.RateLimitError
	if errors.As(err, &rate) {
		out.Diagnostic = &cli.Failure{Code: "RATE_LIMIT", Message: rate.Error()}
	}
	if err == nil && in.Has("save-rules") {
		if err = p.SaveRules(ctx, accountID, in.Value("save-rules"), in.RuleArgs()); err != nil {
			return cli.Result{}, err
		}
	}
	return out, nil
}
