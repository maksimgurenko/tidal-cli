package main

import (
	"context"
	"slices"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func init() { register("playlist refresh", refreshPreview) }

func refreshPreview(ctx context.Context, rt *runtime, in cli.Input) error {
	ref, _ := cli.ParseRef(in.Args[0], "playlist")
	grants := []string{"playlists.read"}
	if ref.Name != "" {
		grants = append(grants, "collection.read")
	}
	return runPreview(ctx, rt, in, func(p *store.Profile) (review.Proposal, error) {
		env, evidence, err := previewEnvironment(ctx, rt, p, grants...)
		if err != nil {
			return review.Proposal{}, err
		}
		target, err := resolvePlaylist(ctx, evidence, ref)
		if err != nil {
			return review.Proposal{}, err
		}
		before, err := evidence.Playlist(ctx, target.PlaylistID())
		if err != nil {
			return review.Proposal{}, cli.PreviewError(readError(err), target.ID)
		}
		if !slices.Contains(env.Grants, "playlists.write") || before.OwnerID != "" && before.OwnerID != env.AccountID {
			return review.Proposal{}, cli.PreviewError(review.ErrReadOnly, target.ID)
		}
		intent, err := in.RefreshIntent(ctx, evidence, target, before, env.Country)
		if err != nil {
			return review.Proposal{}, cli.PreviewError(readError(err), target.ID)
		}
		env.Evidence = cli.NewRefreshSnapshot(evidence, before)
		result, err := review.Preview(ctx, env, intent)
		return result, cli.PreviewError(readError(err), target.ID)
	})
}
