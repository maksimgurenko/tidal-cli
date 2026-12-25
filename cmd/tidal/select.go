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
	if in.Has("rules") || in.Has("save-rules") {
		return cli.Fail(1, "UNAVAILABLE", "Named rules are disabled in this build.")
	}
	rules, err := in.SelectionRules()
	if err != nil {
		return err
	}
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	var user library.Personal
	var grants []string
	if slices.Contains(in.Options["from"], "favorites") || slices.Contains(in.Options["exclude"], "favorites") {
		grants = []string{"collection.read"}
		user, err = personalLibrary(ctx, rt, p, grants...)
		if err != nil {
			return errors.Join(err, p.Close())
		}
	}
	client, country, err := catalog(ctx, rt, p)
	if err != nil {
		return errors.Join(err, p.Close())
	}
	app := tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
	readers := playlistReaders(rt, p, app, grants...)
	result, err := library.BuildSelection(ctx, readers, user, in.SelectionSources, rules)
	if closeErr := p.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	var failure *cli.Failure
	if errors.Is(err, context.Canceled) || errors.As(err, &failure) && failure.Exit == 3 {
		return err
	}
	out, renderErr := in.SelectionResult(result, err)
	if renderErr != nil {
		return renderErr
	}
	var rate tidal.RateLimitError
	if errors.As(err, &rate) {
		out.Diagnostic = &cli.Failure{Code: "RATE_LIMIT", Message: rate.Error()}
	}
	return in.Deliver(out)
}
