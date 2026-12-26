package library

import (
	"context"
	"fmt"
	"net/url"

	"tidal-cli/internal/music"
)

type PlaylistRoute int

const (
	PlaylistByID PlaylistRoute = iota
	PublicPlaylist
	PersonalPlaylist
)

// ErrPlaylistRestricted requires a specific service signal. An ordinary
// access denial, including one from a token provider, is insufficient.
var ErrPlaylistRestricted = fmt.Errorf("Playlist requires personal access. %w", ErrAccess)

type PlaylistReaders struct {
	App      Reader
	Personal func(context.Context) (Reader, error)
}

// Playlist pins the reader selected by direct metadata lookup for every page.
type Playlist struct {
	Metadata Resource
	reader   Reader
	personal bool
}

func (rs PlaylistReaders) Open(ctx context.Context, id music.PlaylistID, route PlaylistRoute) (Playlist, error) {
	if id == "" || id == "." || id == ".." {
		return Playlist{}, ErrPage
	}
	if route != PersonalPlaylist {
		if rs.App == nil {
			return Playlist{}, ErrAccess
		}
		p, err := openPlaylist(ctx, rs.App, id)
		if route != PlaylistByID || err != ErrPlaylistRestricted {
			return p, err
		}
	}
	if rs.Personal == nil {
		return Playlist{}, ErrAccess
	}
	r, err := rs.Personal(ctx)
	if err != nil {
		return Playlist{}, err
	}
	p, err := openPlaylist(ctx, r, id)
	if err != nil {
		return Playlist{}, err
	}
	p.personal = true
	return p, nil
}

func openPlaylist(ctx context.Context, r Reader, id music.PlaylistID) (Playlist, error) {
	q := Query{Source: "playlist:" + string(id), Path: "/v2/playlists/" + url.PathEscape(string(id)), Include: []string{"owners"}}
	page, err := r.ReadPage(ctx, q, "")
	if err != nil {
		return Playlist{}, err
	}
	if len(page.Rows) != 1 || page.Rows[0].Key != (music.ResourceKey{Type: music.Playlists, ID: string(id)}) || page.Next != "" || page.NextError != nil {
		return Playlist{}, ErrPage
	}
	return Playlist{Metadata: page.Rows[0], reader: r}, nil
}

func Browse(ctx context.Context, p Playlist, track music.TrackID, opt Options) (Result, error) {
	id := p.Metadata.Key.ID
	q := Query{
		Source: "playlist:" + id, Path: "/v2/playlists/" + url.PathEscape(id) + "/relationships/items",
		Include: []string{"items", "items.artists", "items.albums", "items.usageRules"},
		Filter:  string(encode([]any{track, p.personal, p.Metadata.Revision})),
	}
	if track != "" {
		q.Match = func(row Resource) bool { return row.Key.Type == music.Tracks && row.Key.ID == string(track) }
	}
	result, err := Read(ctx, p.reader, q, opt)
	if err == nil && track == "" && opt.Cursor == "" && result.Next == "" {
		tracks := 0
		for _, row := range result.Rows {
			if row.Key.Type == music.Tracks {
				tracks++
			}
		}
		m := p.Metadata
		if m.EntryCount != nil && *m.EntryCount != len(result.Rows) || m.TrackCount != nil && *m.TrackCount != tracks {
			result.Complete = false
			result.Issues = []Issue{{q.Source, ErrPage.Error()}}
			err = ErrPage
		}
	}
	for i := range result.Rows {
		result.Rows[i].PlaylistID = music.PlaylistID(id)
	}
	return result, err
}

// Snapshot performs one fresh traversal. A required write check must compare
// independent observations and validate item identity before using them.
func Snapshot(ctx context.Context, rs PlaylistReaders, id music.PlaylistID, route PlaylistRoute) (music.Snapshot, error) {
	p, err := rs.Open(ctx, id, route)
	if err != nil {
		return music.Snapshot{}, err
	}
	s, err := p.InspectSnapshot(ctx)
	if err != nil {
		return music.Snapshot{}, err
	}
	return s, nil
}

// InspectSnapshot retains a readable prefix on interrupted traversals.
// Use Snapshot for required reads, which must discard partial results.
func (p Playlist) InspectSnapshot(ctx context.Context) (music.Snapshot, error) {
	result, err := Browse(ctx, p, "", Options{All: true})
	if err != nil && result.Pages == 0 {
		return music.Snapshot{}, err
	}
	m := p.Metadata
	id := music.PlaylistID(m.Key.ID)
	s := music.Snapshot{ID: id, Name: m.Name, Description: m.Description, Owner: m.Owner, OwnerID: music.AccountID(m.OwnerID),
		PlaylistType: m.PlaylistType, Visibility: m.Visibility, Link: m.Link, Revision: m.Revision, Entries: make([]music.Occurrence, len(result.Rows))}
	for i, r := range result.Rows {
		e := music.Occurrence{PlaylistID: id, Position: r.Position, Resource: r.Key, ItemID: r.ItemID, Track: r.Track, AccessLimitation: r.AccessLimitation}
		if r.Key.Type != music.Tracks {
			e.Other = &music.Media{Title: r.Title, Duration: r.Duration, Link: r.Link}
		}
		s.Entries[i] = e
	}
	return s, err
}
