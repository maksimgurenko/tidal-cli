package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() { register("show", show) }

func show(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	client, country, err := catalog(ctx, rt, p)
	if err != nil {
		return errors.Join(err, p.Close())
	}
	app := tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
	result, notes, err := cli.Inspect(ctx, rt.Gates, in.Args, playlistReaders(rt, p, app), readError)
	if err = errors.Join(err, p.Close()); err != nil {
		return err
	}
	for _, note := range notes {
		if err := in.Progress(note); err != nil {
			return err
		}
	}
	return in.Deliver(result)
}
