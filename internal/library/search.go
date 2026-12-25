package library

import (
	"context"
	"net/url"
	"strings"

	"tidal-cli/internal/music"
)

// Search pages the selected relationship, keeping the original rank even
// when only some artist credits match. Kind is a singular CLI resource kind.
func Search(ctx context.Context, r Reader, kind, text, artist string, opt Options) (Result, error) {
	rel := kind + "s"
	q := Query{Source: text, Path: "/v2/searchResults", Relationship: rel, Params: url.Values{"filter[query]": {text}}, Filter: artist}
	switch rel {
	case music.Tracks:
		q.Include = []string{rel, "tracks.artists", "tracks.albums", "tracks.usageRules"}
		if artist != "" {
			q.Match = func(row Resource) bool {
				for _, credit := range row.Artists {
					if strings.EqualFold(credit.Name, artist) {
						return true
					}
				}
				return false
			}
		}
	case music.Albums:
		q.Include = []string{rel, "albums.artists"}
	case music.Playlists:
		q.Include = []string{rel, "playlists.owners"}
	case music.Artists:
	default:
		return Result{}, ErrPage
	}
	return Read(ctx, r, q, opt)
}

func Suggest(ctx context.Context, r Reader, text string, opt Options) (Result, error) {
	return Read(ctx, r, Query{Source: text, Path: "/v2/searchSuggestions", Relationship: "directHits", Params: url.Values{"filter[query]": {text}}}, opt)
}

func SearchISRC(ctx context.Context, r Reader, isrc string, opt Options) (Result, error) {
	return Read(ctx, r, Query{Source: isrc, Path: "/v2/tracks", Params: url.Values{"filter[isrc]": {isrc}}, Include: []string{"artists", "albums", "usageRules"}}, opt)
}
