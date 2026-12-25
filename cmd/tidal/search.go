package main

import (
	"context"
	"errors"
	"strings"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() {
	for _, path := range []string{"search track", "search artist", "search album", "search playlist", "suggest"} {
		register(path, search)
	}
}

func catalogReader(ctx context.Context, rt *runtime) (tidal.Reader, error) {
	p, err := store.Open(ctx)
	if err != nil {
		return tidal.Reader{}, sessionError(err)
	}
	client, country, err := catalog(ctx, rt, p)
	if err = errors.Join(err, p.Close()); err != nil {
		return tidal.Reader{}, err
	}
	return tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}, nil
}

func readError(err error) error {
	var rate tidal.RateLimitError
	switch {
	case errors.Is(err, library.ErrCursor):
		return cli.Fail(2, "CURSOR", library.ErrCursor.Error())
	case errors.Is(err, library.ErrAccess):
		return cli.Fail(3, "ACCESS", library.ErrAccess.Error())
	case errors.As(err, &rate):
		return cli.Fail(1, "RATE_LIMIT", rate.Error())
	default:
		return sessionError(err)
	}
}

func deliverPage(in cli.Input, kind string, result library.Result, err error) error {
	if err != nil && (result.Pages == 0 || errors.Is(err, context.Canceled)) {
		return readError(err)
	}
	out := cli.PageResult(kind, result)
	var rate tidal.RateLimitError
	if errors.As(err, &rate) {
		out.Diagnostic = &cli.Failure{Code: "RATE_LIMIT", Message: rate.Error()}
	}
	return in.Deliver(out)
}

func search(ctx context.Context, rt *runtime, in cli.Input) error {
	reader, err := catalogReader(ctx, rt)
	if err != nil {
		return err
	}
	kind := strings.TrimPrefix(in.Path, "search ")
	opt := in.PageOptions()
	var result library.Result
	switch {
	case in.Path == "suggest":
		kind = "suggestion"
		result, err = library.Suggest(ctx, reader, in.Args[0], opt)
	case in.Has("isrc"):
		result, err = library.SearchISRC(ctx, reader, in.Value("isrc"), opt)
	default:
		result, err = library.Search(ctx, reader, kind, in.Args[0], in.Value("artist"), opt)
	}
	return deliverPage(in, kind, result, err)
}
