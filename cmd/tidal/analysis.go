package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func withAnalysis(ctx context.Context, rt *runtime, in cli.Input, fn func(context.Context, cli.Input, *cli.Analysis) (cli.Result, error)) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	client, country, err := catalog(ctx, rt, p)
	if err != nil {
		return errors.Join(err, p.Close())
	}
	app := tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
	readers := playlistReaders(rt, p, app)
	a := cli.Analysis{App: app, ReadError: readError, Open: func(ctx context.Context, raw string) (library.Playlist, error) {
		return openPlaylist(ctx, rt, p, readers, raw)
	}}
	result, err := fn(ctx, in, &a)
	if err = errors.Join(err, p.Close()); err != nil {
		return err
	}
	if a.Note != "" {
		if err := in.Progress(a.Note); err != nil {
			return err
		}
	}
	result.Issues = append(result.Issues, a.Issues...)
	if a.Diagnostic != nil {
		result.Diagnostic = a.Diagnostic
	}
	return in.Deliver(result)
}
