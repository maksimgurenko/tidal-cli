package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() {
	register("mix list", mix)
	register("mix tracks", mix)
}

func mix(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	client, me, err := personal(ctx, rt, p, "recommendations.read")
	if err != nil {
		return errors.Join(err, p.Close())
	}
	r := tidal.MixReader{Reader: tidal.Reader{Client: client, Country: me.Country, BaseURL: rt.BaseURL, Now: rt.Now}, AccountID: me.AccountID}
	if in.Path == "mix list" {
		result, err := library.ListMixes(ctx, r, in.PageOptions())
		return closeAndDeliverPage(p, in, "mix", result, err)
	}
	result, err := library.MixTracks(ctx, r, in.Args[0], in.PageOptions())
	if result.Pages == 0 {
		switch {
		case errors.Is(err, library.ErrAmbiguousMix):
			return errors.Join(p.Close(), cli.Fail(4, "AMBIGUOUS_MIX", library.ErrAmbiguousMix.Error()))
		case errors.Is(err, library.ErrNotFound):
			return errors.Join(p.Close(), cli.Fail(4, "MIX_NOT_FOUND", "No matching personal mix. Check tidal mix list --all."))
		}
	}
	return closeAndDeliverPage(p, in, "track", result, err)
}
