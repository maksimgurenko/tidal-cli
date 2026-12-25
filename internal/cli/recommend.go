package cli

import (
	"context"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

func (in Input) Recommend(ctx context.Context, rs library.PlaylistReaders) (library.Result, error) {
	var seeds []library.RecommendationSeed
	for _, arg := range in.Args {
		ref, _ := ParseRef(arg, "")
		seed := library.RecommendationSeed{Key: ref.ResourceKey()}
		if ref.Kind == "playlist" {
			seed.Route = PlaylistRoute(arg)
		}
		seeds = append(seeds, seed)
	}
	var exclude []music.ArtistID
	for _, arg := range in.Options["exclude-artist"] {
		ref, _ := ParseRef(arg, "artist")
		exclude = append(exclude, music.ArtistID(ref.ID))
	}
	return library.Recommend(ctx, rs, seeds, exclude, in.PageOptions())
}
