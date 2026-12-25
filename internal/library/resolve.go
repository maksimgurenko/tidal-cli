package library

import (
	"context"
	"net/url"
	"strings"

	"tidal-cli/internal/music"
)

// Resolve reads only the requested identity, without alternative lookup.
// The route applies only to playlists. Each call makes a fresh observation.
func Resolve(ctx context.Context, readers PlaylistReaders, key music.ResourceKey, route PlaylistRoute) (Resource, error) {
	if key.ID == "" || key.ID == "." || key.ID == ".." {
		return Resource{}, ErrPage
	}
	q := Query{Source: strings.TrimSuffix(key.Type, "s") + ":" + key.ID, Path: "/v2/" + key.Type + "/" + url.PathEscape(key.ID)}
	switch key.Type {
	case music.Playlists:
		p, err := readers.Open(ctx, music.PlaylistID(key.ID), route)
		return p.Metadata, err
	case music.Tracks:
		q.Include = []string{"artists", "albums", "usageRules"}
	case music.Albums:
		q.Include = []string{"artists"}
	case music.Artists:
	default:
		return Resource{}, ErrPage
	}
	if readers.App == nil {
		return Resource{}, ErrAccess
	}
	page, err := readers.App.ReadPage(ctx, q, "")
	if err != nil {
		return Resource{}, err
	}
	if len(page.Rows) != 1 || page.Rows[0].Key != key || page.Next != "" || page.NextError != nil {
		return Resource{}, ErrPage
	}
	row := page.Rows[0]
	if key.Type == music.Tracks && (row.Track == nil || row.Track.ResourceKey() != key) {
		return Resource{}, ErrPage
	}
	return row, nil
}

// Alternatives returns full recordings for analysis. Nil denotes missing
// evidence or a failed traversal. Only complete searches can return [].
func Alternatives(ctx context.Context, app Reader, original music.Track) ([]music.Track, string, error) {
	if strings.TrimSpace(original.ISRC) == "" {
		return nil, "Alternatives unknown. No ISRC supplied.", nil
	}
	result, err := SearchISRC(ctx, app, original.ISRC, Options{All: true})
	if err != nil {
		return nil, "Alternatives unknown. ISRC lookup failed.", err
	}
	candidates := []music.Track{}
	seen := map[music.TrackID]bool{original.ID: true}
	for _, row := range result.Rows {
		t := row.Track
		if t == nil || t.ID == "" || t.ResourceKey() != row.Key {
			return nil, "Alternatives unknown. Invalid ISRC result.", ErrPage
		}
		if !seen[t.ID] && t.ISRC == original.ISRC && t.Availability == music.Available && t.Region == original.Region {
			candidates = append(candidates, *t)
			seen[t.ID] = true
		}
	}
	return candidates, "", nil
}
