package main

import (
	"context"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
)

func init() {
	register("playlist create", insertPreview)
	register("playlist add", insertPreview)
}

func insertPreview(ctx context.Context, rt *runtime, in cli.Input) error {
	if in.Has("stdin") {
		return cli.Fail(1, "UNAVAILABLE", "Piped input is disabled in this build.")
	}
	var ids []string
	for _, arg := range in.Args[1:] {
		track, _ := cli.ParseRef(arg, "track")
		ids = append(ids, track.ID)
	}
	var ref cli.Ref
	if in.Path == "playlist add" {
		ref, _ = cli.ParseRef(in.Args[0], "playlist")
	}
	return previewIntent(ctx, rt, in, ref, func(target cli.Ref) review.Intent { return in.InsertIntent(target, ids) }, "playlists.read")
}
