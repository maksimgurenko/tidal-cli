package main

import (
	"context"
	"math/rand/v2"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
)

func init() {
	for _, command := range []string{"playlist move", "playlist sort", "playlist shuffle"} {
		register(command, reorderPreview(rand.Shuffle))
	}
}

func reorderPreview(shuffle func(int, func(int, int))) handler {
	return func(ctx context.Context, rt *runtime, in cli.Input) error {
		ref, _ := cli.ParseRef(in.Args[0], "playlist")
		return previewIntent(ctx, rt, in, ref, func(target cli.Ref) review.Intent { return in.ReorderIntent(target, shuffle) }, "playlists.read")
	}
}
