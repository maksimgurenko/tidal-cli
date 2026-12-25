package main

import (
	"context"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func init() {
	register("playlist duplicate", copyPreview)
	register("playlist merge", copyPreview)
	register("playlist copy", copyPreview)
}

func copyPreview(ctx context.Context, rt *runtime, in cli.Input) error {
	refs := make([]cli.Ref, len(in.Args))
	var dest cli.Ref
	if in.Has("to") {
		dest, _ = cli.ParseRef(in.Value("to"), "playlist")
	}
	named := dest.Name != ""
	for i, arg := range in.Args {
		refs[i], _ = cli.ParseRef(arg, "playlist")
		named = named || refs[i].Name != ""
	}
	grants := []string{"playlists.read"}
	if named {
		grants = append(grants, "collection.read")
	}
	return runPreview(ctx, rt, in, func(p *store.Profile) (review.Proposal, error) {
		env, evidence, err := previewEnvironment(ctx, rt, p, grants...)
		if err != nil {
			return review.Proposal{}, err
		}
		target, err := resolvePlaylist(ctx, evidence, dest)
		if err != nil {
			return review.Proposal{}, err
		}
		for i, ref := range refs {
			refs[i], err = resolvePlaylist(ctx, evidence, ref)
			if err != nil {
				return review.Proposal{}, err
			}
		}
		intent, err := in.CopyIntent(ctx, evidence, target, refs)
		if err != nil {
			return review.Proposal{}, cli.PreviewError(readError(err), target.ID)
		}
		result, err := review.Preview(ctx, env, intent)
		return result, cli.PreviewError(readError(err), target.ID)
	})
}
