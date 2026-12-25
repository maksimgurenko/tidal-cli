package main

import (
	"context"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() { register("playlist entries", playlistEntries) }

type personalPlaylistReader struct {
	tidal.Reader
	account string
}

func (r personalPlaylistReader) Binding() string {
	return r.Reader.Binding() + "|personal|" + r.account
}

// The caller keeps the profile locked for the lifetime of both readers.
func playlistReaders(rt *runtime, p *store.Profile, app library.Reader) library.PlaylistReaders {
	var user library.Reader
	return library.PlaylistReaders{App: app, Personal: func(ctx context.Context) (library.Reader, error) {
		if user == nil {
			client, me, err := personal(ctx, rt, p, "user.read", "playlists.read")
			if err != nil {
				return nil, err
			}
			user = personalPlaylistReader{tidal.Reader{Client: client, Country: me.Country, BaseURL: rt.BaseURL, Now: rt.Now}, string(me.AccountID)}
		}
		return user, nil
	}}
}

func playlistEntries(ctx context.Context, rt *runtime, in cli.Input) error {
	ref, _ := cli.ParseRef(in.Args[0], "playlist")
	if ref.Name != "" {
		return cli.Fail(1, "UNAVAILABLE", "Playlist name lookup is disabled in this build.")
	}
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	rt.OnClose(p)
	client, country, err := catalog(ctx, rt, p)
	if err != nil {
		return err
	}
	app := tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
	readers := playlistReaders(rt, p, app)
	list, err := readers.Open(ctx, ref.PlaylistID(), cli.PlaylistRoute(in.Args[0]))
	if err != nil {
		return readError(err)
	}
	result, err := library.Browse(ctx, list, in.EntryTrack(), in.PageOptions())
	return deliverPage(in, "entry", result, err)
}
