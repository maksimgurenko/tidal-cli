package library

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"

	"tidal-cli/internal/music"
)

type RecommendationSeed struct {
	Key   music.ResourceKey
	Route PlaylistRoute
}

var ErrRankingChanged = errors.New("Recommendation inputs or ranking changed. Restart without --cursor.")

// RankRecommendations accepts track IDs in occurrence order, including repeats.
// Refresh can use the IDs from its existing snapshot without rereading the list.
func RankRecommendations(ctx context.Context, r Reader, ids []music.TrackID, exclude []music.ArtistID) (Result, error) {
	seeds := distinctSeeds(ids)
	return rank(ctx, r, seeds, exclude)
}

func distinctSeeds(ids []music.TrackID) []music.TrackID {
	seen := make(map[music.TrackID]bool)
	var seeds []music.TrackID
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			seeds = append(seeds, id)
		}
	}
	return seeds
}

func rank(ctx context.Context, r Reader, seeds []music.TrackID, exclude []music.ArtistID) (Result, error) {
	blocked := map[music.TrackID]bool{}
	for _, id := range seeds {
		blocked[id] = true
	}
	index := map[music.TrackID]int{}
	var out Result
	for _, seed := range seeds {
		result, err := Similar(ctx, r, music.ResourceKey{Type: music.Tracks, ID: string(seed)}, Options{All: true})
		out.Pages += result.Pages
		if err != nil {
			return Result{Pages: out.Pages, Issues: result.Issues}, err
		}
		for _, row := range result.Rows {
			id := row.Track.ID
			if blocked[id] {
				continue
			}
			for _, artist := range row.Track.Artists {
				if slices.Contains(exclude, artist.ID) {
					blocked[id] = true
					break
				}
			}
			if blocked[id] {
				continue
			}
			if i, ok := index[id]; ok {
				// Visits for each seed are contiguous, so only the last credit can repeat.
				credits := out.Rows[i].Seeds
				if credits[len(credits)-1] != row.Seeds[0] {
					out.Rows[i].Seeds = append(credits, row.Seeds[0])
				}
				continue
			}
			index[id] = len(out.Rows)
			out.Rows = append(out.Rows, row)
		}
	}
	// A later occurrence may supply additional artist credits.
	out.Rows = slices.DeleteFunc(out.Rows, func(row Resource) bool { return blocked[row.Track.ID] })
	for i := range out.Rows {
		out.Rows[i].Position = i + 1
	}
	out.Complete = true
	return out, nil
}

func Recommend(ctx context.Context, rs PlaylistReaders, inputs []RecommendationSeed, exclude []music.ArtistID, opt Options) (Result, error) {
	if opt.Limit < 0 || opt.All && (opt.Limit != 0 || opt.Cursor != "") {
		return Result{}, ErrCursor
	}
	if opt.Limit == 0 {
		opt.Limit = 20
	}
	var c continuation
	if opt.Cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(opt.Cursor)
		if err != nil || json.Unmarshal(b, &c) != nil || c.Offset <= 0 || c.Digest == "" {
			return Result{}, ErrCursor
		}
	}
	var ids []music.TrackID
	for _, input := range inputs {
		switch input.Key.Type {
		case music.Tracks:
			ids = append(ids, music.TrackID(input.Key.ID))
		case music.Playlists:
			snapshot, err := Snapshot(ctx, rs, music.PlaylistID(input.Key.ID), input.Route)
			if err != nil {
				return Result{Issues: []Issue{{Input: "playlist:" + input.Key.ID, Reason: err.Error()}}}, err
			}
			for _, entry := range snapshot.Entries {
				if entry.Resource.Type == music.Tracks {
					ids = append(ids, music.TrackID(entry.Resource.ID))
				}
			}
		default:
			return Result{}, ErrPage
		}
	}
	seeds := distinctSeeds(ids)
	result, err := rank(ctx, rs.App, seeds, exclude)
	if err != nil || opt.All {
		return result, err
	}
	type credit struct {
		ID    music.TrackID
		Seeds []string
	}
	credits := make([]credit, len(result.Rows))
	for i, row := range result.Rows {
		credits[i] = credit{row.Track.ID, row.Seeds}
	}
	binding := sha256.Sum256(encode([]any{"recommend", rs.App.Binding(), inputs, exclude, opt.Limit, seeds, credits}))
	if opt.Cursor != "" && (c.Offset >= len(result.Rows) || (continuation{Offset: c.Offset}).token(binding) != opt.Cursor) {
		return Result{}, ErrRankingChanged
	}
	end := c.Offset + min(opt.Limit, len(result.Rows)-c.Offset)
	if end < len(result.Rows) {
		result.Next = (continuation{Offset: end}).token(binding)
	}
	result.Rows = result.Rows[c.Offset:end]
	return result, nil
}
