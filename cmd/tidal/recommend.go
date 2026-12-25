package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() { register("recommend", recommend) }

func recommend(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	client, country, err := catalog(ctx, rt, p)
	if err != nil {
		return errors.Join(err, p.Close())
	}
	app := tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
	result, err := in.Recommend(ctx, playlistReaders(rt, p, app))
	if closeErr := p.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	if errors.Is(err, library.ErrRankingChanged) {
		return cli.Fail(5, "RANKING_CHANGED", err.Error())
	}
	if len(result.Issues) == 0 || errors.Is(err, context.Canceled) {
		return deliverPage(in, "track", result, err)
	}
	// Even the first source failing invalidates the entire ranking.
	out := cli.PageResult("track", result)
	var rate tidal.RateLimitError
	if errors.As(err, &rate) {
		out.Diagnostic = &cli.Failure{Code: "RATE_LIMIT", Message: rate.Error()}
	}
	return in.Deliver(out)
}
