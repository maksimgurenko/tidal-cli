package cli

import (
	"context"
	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

func addDiscoveryFields(row Row, r library.Resource) {
	if r.Seeds != nil {
		row["seeds"] = r.Seeds
	}
	if r.StationID != "" {
		row["stationId"] = r.StationID
	}
}

func (in Input) Discover(ctx context.Context, r library.Reader) (string, library.Result, error) {
	fixed := map[string]string{"artist releases": "artist", "album tracks": "album"}[in.Path]
	ref, err := ParseRef(in.Args[0], fixed)
	if err != nil {
		return "", library.Result{}, Fail(2, "INVALID_VALUE", "Invalid discovery reference.")
	}
	seed := music.ResourceKey{Type: ref.Kind + "s", ID: ref.ID}
	opt := in.PageOptions()
	var result library.Result
	kind := "track"
	switch in.Path {
	case "artist releases":
		kind = "album"
		result, err = library.ArtistReleases(ctx, r, music.ArtistID(ref.ID), opt)
	case "album tracks":
		result, err = library.AlbumTracks(ctx, r, music.AlbumID(ref.ID), opt)
	case "similar":
		kind = ref.Kind
		result, err = library.Similar(ctx, r, seed, opt)
	case "radio":
		result, err = library.Radio(ctx, r, seed, opt)
	}
	return kind, result, err
}
