package main

import (
	"context"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func init() {
	register("collection save", collectionPreview)
	register("collection remove", collectionPreview)
}

func collectionPreview(ctx context.Context, rt *runtime, in cli.Input) error {
	return runPreview(ctx, rt, in, func(p *store.Profile) (review.Proposal, error) {
		env, evidence, err := previewEnvironment(ctx, rt, p, "collection.read", "collection.write")
		if err != nil {
			return review.Proposal{}, err
		}
		app, err := evidence.Catalog(ctx)
		if err != nil {
			return review.Proposal{}, cli.PreviewError(readError(err), "")
		}
		env.Evidence = cli.NewCollectionSnapshot(evidence)
		intent, err := in.CollectionIntent(ctx, playlistReaders(rt, p, app), env.Evidence)
		if err != nil {
			return review.Proposal{}, cli.PreviewError(readError(err), "")
		}
		result, err := review.Preview(ctx, env, intent)
		return result, cli.PreviewError(readError(err), "")
	})
}
