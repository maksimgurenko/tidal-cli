package library

import (
	"context"
	"strings"

	"tidal-cli/internal/music"
	"tidal-cli/internal/selection"
)

type SelectionSource struct {
	Source   string `json:"source"`
	Excluded bool   `json:"excluded"`
}

type SourceCoverage struct {
	SelectionSource
	Examined int  `json:"examined"`
	Complete bool `json:"complete"`
}

type SelectionResult struct {
	Sources []SourceCoverage
	selection.Selection
}

// BuildSelection reads every explicit occurrence, including repeated sources.
// No partial pool can enter the solver, even when only an exclusion failed.
func BuildSelection(ctx context.Context, readers PlaylistReaders, user Personal, sources []SelectionSource, rules selection.Rules) (SelectionResult, error) {
	out := SelectionResult{Sources: make([]SourceCoverage, len(sources))}
	for i, s := range sources {
		out.Sources[i].SelectionSource = s
	}
	rules.ExcludedIDs = make(map[music.TrackID]bool)
	var pool []selection.Candidate
	for i, s := range sources {
		coverage := &out.Sources[i]
		kind, id, _ := strings.Cut(s.Source, ":")
		rows, err := sourceTracks(ctx, readers, user, kind, id)
		for _, row := range rows {
			if row.Key.Type != music.Tracks {
				continue
			}
			if row.Track == nil || row.Key.ID == "" || row.Track.ResourceKey() != row.Key {
				return out, ErrPage
			}
			coverage.Examined++
			if s.Excluded {
				rules.ExcludedIDs[row.Track.ID] = true
				continue
			}
			origin := selection.Origin{SourceIndex: i + 1, Position: row.Position, EntryID: row.ItemID}
			if kind == "similar" {
				origin.Seed = music.TrackID(id)
			}
			pool = append(pool, selection.Candidate{Track: *row.Track, Rank: len(pool) + 1, Origins: []selection.Origin{origin}})
		}
		if err != nil {
			return out, err
		}
		coverage.Complete = true
	}
	var err error
	out.Selection, err = selection.Build(pool, rules)
	return out, err
}

func sourceTracks(ctx context.Context, readers PlaylistReaders, user Personal, kind, id string) ([]Resource, error) {
	all := Options{All: true}
	var result Result
	var err error
	switch kind {
	case "favorites":
		if user.Reader == nil {
			return nil, ErrAccess
		}
		result, err = user.Collection(ctx, "track", all)
	case "playlist":
		list, e := readers.Open(ctx, music.PlaylistID(id), PlaylistByID)
		if e != nil {
			return nil, e
		}
		result, err = Browse(ctx, list, "", all)
	case "album":
		result, err = AlbumTracks(ctx, readers.App, music.AlbumID(id), all)
	case "artist":
		releases, e := ArtistReleases(ctx, readers.App, music.ArtistID(id), all)
		if e != nil {
			return nil, e
		}
		var tracks []Resource
		for _, release := range releases.Rows {
			album, e := AlbumTracks(ctx, readers.App, music.AlbumID(release.Key.ID), all)
			for _, row := range album.Rows {
				row.Position = len(tracks) + 1
				tracks = append(tracks, row)
			}
			if e != nil {
				return tracks, e
			}
		}
		return tracks, nil
	case "similar":
		result, err = Similar(ctx, readers.App, music.ResourceKey{Type: music.Tracks, ID: id}, all)
	default:
		return nil, ErrPage
	}
	return result.Rows, err
}

// RuleStore persists only validated selection instructions in their argument
// order. The caller holds the profile lock across lookup, selection and save.
type RuleStore interface {
	LoadRules(ctx context.Context, account, name string) ([]string, error)
	SaveRules(ctx context.Context, account, name string, args []string) error
}
