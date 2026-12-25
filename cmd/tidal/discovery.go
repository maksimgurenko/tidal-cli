package main

import (
	"context"

	"tidal-cli/internal/cli"
)

func init() {
	for _, path := range []string{"artist releases", "album tracks", "similar", "radio"} {
		register(path, discover)
	}
}

func discover(ctx context.Context, rt *runtime, in cli.Input) error {
	r, err := catalogReader(ctx, rt)
	if err != nil {
		return err
	}
	kind, result, err := in.Discover(ctx, r)
	return deliverPage(in, kind, result, err)
}
