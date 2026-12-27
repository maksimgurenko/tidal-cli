package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() { register("playlist entries", playlistEntries) }

// The caller keeps the profile locked for the lifetime of both readers.
func playlistReaders(rt *runtime, p *store.Profile, app library.Reader, extraGrants ...string) library.PlaylistReaders {
	var user library.Reader
	return library.PlaylistReaders{App: app, Personal: func(ctx context.Context) (library.Reader, error) {
		// Named directory entries already carry a known reader. Never pivot
		// from an app lookup to personal credentials without separate evidence.
		if err := rt.Gates.Require("playlist restricted fallback"); err != nil {
			return nil, err
		}
		if user == nil {
			grants := append([]string{"user.read", "playlists.read"}, extraGrants...)
			reader, err := personalLibrary(ctx, rt, p, grants...)
			if err != nil {
				return nil, err
			}
			user = reader
		}
		return user, nil
	}}
}

func playlistEntries(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	client, country, err := catalog(ctx, rt, p)
	if err != nil {
		return errors.Join(err, p.Close())
	}
	app := tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
	list, err := openPlaylist(ctx, rt, p, playlistReaders(rt, p, app), in.Args[0])
	if err != nil {
		return errors.Join(readError(err), p.Close())
	}
	result, err := library.Browse(ctx, list, in.EntryTrack(), in.PageOptions())
	return closeAndDeliverPage(p, in, "entry", result, err)
}

func openPlaylist(ctx context.Context, rt *runtime, p *store.Profile, readers library.PlaylistReaders, raw string) (library.Playlist, error) {
	ref, _ := cli.ParseRef(raw, "playlist")
	if ref.Name == "" {
		return readers.Open(ctx, ref.PlaylistID(), cli.PlaylistRoute(raw))
	}
	user, err := personalLibrary(ctx, rt, p, "playlists.read", "collection.read")
	if err != nil {
		return library.Playlist{}, err
	}
	row, err := namedPlaylist(ctx, user, ref.Name)
	if err != nil {
		return library.Playlist{}, err
	}
	return user.Listed(row, readers.App), nil
}
