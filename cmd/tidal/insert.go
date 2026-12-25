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
	ids, report, err := in.TrackInputs()
	if err != nil {
		return err
	}
	var ref cli.Ref
	if in.Path != "playlist create" {
		ref, _ = cli.ParseRef(in.Args[0], "playlist")
	}
	return previewIntent(ctx, rt, in, ref, func(target cli.Ref) review.Intent {
		intent := in.InsertIntent(target, ids)
		intent.Report = report
		return intent
	}, "playlists.read")
}
