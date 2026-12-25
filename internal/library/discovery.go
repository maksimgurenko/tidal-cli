package library

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"tidal-cli/internal/music"
)

func relationshipQuery(key music.ResourceKey, rel, target string) Query {
	q := Query{
		Source:  strings.TrimSuffix(key.Type, "s") + ":" + key.ID,
		Path:    "/v2/" + key.Type + "/" + url.PathEscape(key.ID) + "/relationships/" + rel,
		Include: []string{rel},
	}
	switch target {
	case music.Albums:
		q.Include = append(q.Include, rel+".artists")
	case music.Tracks:
		q.Include = append(q.Include, rel+".artists", rel+".albums", rel+".usageRules")
		if rel == "items" {
			q.Match = func(row Resource) bool { return row.Key.Type == music.Tracks }
		}
	}
	return q
}

// Mixed item relationships may include videos. Keep them through paging so
// positions always refer to the original release or playlist.
type discoveryReader struct {
	Reader
	target string
}

func (r discoveryReader) ReadPage(ctx context.Context, q Query, link string) (Page, error) {
	p, err := r.Reader.ReadPage(ctx, q, link)
	if err != nil {
		return Page{}, err
	}
	for _, row := range p.Rows {
		if row.Key.ID == "" || row.Key.ID == "." || row.Key.ID == ".." {
			return Page{}, ErrPage
		}
		if q.Match != nil && row.Key.Type == music.Videos {
			continue
		}
		if row.Key.Type != r.target || r.target == music.Tracks && (row.Track == nil || row.Track.ResourceKey() != row.Key) {
			return Page{}, ErrPage
		}
	}
	return p, nil
}

func browse(ctx context.Context, r Reader, key music.ResourceKey, rel, target string, opt Options) (Result, error) {
	if key.ID == "" || key.ID == "." || key.ID == ".." {
		return Result{}, ErrPage
	}
	q := relationshipQuery(key, rel, target)
	return Read(ctx, discoveryReader{r, target}, q, opt)
}

func ArtistReleases(ctx context.Context, r Reader, id music.ArtistID, opt Options) (Result, error) {
	return browse(ctx, r, music.ResourceKey{Type: music.Artists, ID: string(id)}, "albums", music.Albums, opt)
}

func AlbumTracks(ctx context.Context, r Reader, id music.AlbumID, opt Options) (Result, error) {
	return browse(ctx, r, music.ResourceKey{Type: music.Albums, ID: string(id)}, "items", music.Tracks, opt)
}

func Similar(ctx context.Context, r Reader, seed music.ResourceKey, opt Options) (Result, error) {
	rel := map[string]string{music.Tracks: "similarTracks", music.Albums: "similarAlbums", music.Artists: "similarArtists"}[seed.Type]
	if rel == "" {
		return Result{}, ErrPage
	}
	result, err := browse(ctx, r, seed, rel, seed.Type, opt)
	for i := range result.Rows {
		result.Rows[i].Seeds = []string{strings.TrimSuffix(seed.Type, "s") + ":" + seed.ID}
	}
	return result, err
}

// Radio linkage identifies playlists. Bind their ordered IDs to the cursor,
// and keep the playlist index alongside each opaque item page link.
type stations struct {
	Reader
	ids []string
}

func (s stations) ReadPage(ctx context.Context, q Query, link string) (Page, error) {
	i := 0
	if link != "" {
		index, next, ok := strings.Cut(link, "|")
		n, err := strconv.Atoi(index)
		if !ok || err != nil || n < 0 || n >= len(s.ids) {
			return Page{}, ErrCursor
		}
		i, link = n, next
	}
	q.Path = "/v2/playlists/" + url.PathEscape(s.ids[i]) + "/relationships/items"
	p, err := s.Reader.ReadPage(ctx, q, link)
	if err != nil {
		return Page{}, err
	}
	for j := range p.Rows {
		p.Rows[j].StationID = s.ids[i]
		p.Rows[j].Seeds = []string{q.Source}
	}
	if p.Next != "" {
		p.Next = strconv.Itoa(i) + "|" + p.Next
	} else if i+1 < len(s.ids) {
		p.Next = strconv.Itoa(i+1) + "|"
		p.NextSource = true
	}
	return p, nil
}

func Radio(ctx context.Context, r Reader, seed music.ResourceKey, opt Options) (Result, error) {
	if seed.Type != music.Tracks && seed.Type != music.Artists {
		return Result{}, ErrPage
	}
	directory, err := browse(ctx, r, seed, "radio", music.Playlists, Options{All: true})
	if err != nil {
		directory.Rows = nil
		directory.Next = ""
		return directory, err
	}
	ids := make([]string, len(directory.Rows))
	for i, row := range directory.Rows {
		ids[i] = row.Key.ID
	}
	if len(ids) == 0 {
		if opt.Cursor != "" {
			return Result{}, ErrCursor
		}
		return directory, nil
	}
	q := relationshipQuery(seed, "items", music.Tracks)
	q.Filter = digest(encode(ids))
	return Read(ctx, stations{discoveryReader{r, music.Tracks}, ids}, q, opt)
}
