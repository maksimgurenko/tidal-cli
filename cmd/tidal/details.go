package main

import (
	"context"

	"tidal-cli/internal/cli"
)

func init() {
	for _, path := range []string{"playlist edit", "playlist clear", "playlist delete"} {
		register(path, detailsPreview)
	}
}

func detailsPreview(ctx context.Context, rt *runtime, in cli.Input) error {
	ref, _ := cli.ParseRef(in.Args[0], "playlist")
	return previewIntent(ctx, rt, in, ref, in.DetailsIntent, "playlists.read")
}
