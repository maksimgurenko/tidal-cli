package main

import (
	"context"

	"tidal-cli/internal/cli"
)

func init() {
	register("playlist rotate", insertPreview)
	register("playlist dedupe", dedupePreview)
}

func dedupePreview(ctx context.Context, rt *runtime, in cli.Input) error {
	ref, _ := cli.ParseRef(in.Args[0], "playlist")
	return previewIntent(ctx, rt, in, ref, in.DedupeIntent, "playlists.read")
}
