package library

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"tidal-cli/internal/music"
)

// Evidence is read-only. Two matching reads cannot detect an edit reversed
// between them or prevent another edit after the second read.
type Evidence struct {
	Personal Personal
	Catalog  func(context.Context) (Reader, error)
}

// Disagreement exposes typed values to review without logging remote data.
// Review decides whether this blocks preview, closes a stale approval or
// leaves an attempted change unverified.
type Disagreement struct {
	field         string
	first, second any
}

func (d *Disagreement) Error() string { return "Independent reads disagree on " + d.field + "." }

func (d *Disagreement) Difference() (string, any, any) { return d.field, d.first, d.second }

var ErrIdentity = errors.New("Missing or duplicate resource or entry identity.")

// Page revisions can cover a different resource than lastModifiedAt on
// playlist metadata. Keep each endpoint's revision independent.
type revisionReader struct {
	Reader
	revisions map[string]string
}

func (r revisionReader) ReadPage(ctx context.Context, q Query, link string) (Page, error) {
	page, err := r.Reader.ReadPage(ctx, q, link)
	if err != nil {
		return Page{}, err
	}
	if prior, ok := r.revisions[q.Path]; ok && prior != page.Revision {
		return Page{}, &Disagreement{"page.revision", prior, page.Revision}
	}
	r.revisions[q.Path] = page.Revision
	return page, nil
}

func matching[T any](ctx context.Context, p Personal, read func(Personal) (T, error), compare func(T, T) error) (T, error) {
	return matchingReads(ctx, p, func(p Personal, _ map[string]string) (T, error) { return read(p) }, compare)
}

func matchingReads[T any](ctx context.Context, p Personal, read func(Personal, map[string]string) (T, error), compare func(T, T) error) (T, error) {
	var zero T
	if p.Reader == nil || p.AccountID == "" {
		return zero, ErrAccess
	}
	firstReader := revisionReader{p.Reader, map[string]string{}}
	secondReader := revisionReader{p.Reader, map[string]string{}}
	p.Reader = firstReader
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	first, err := read(p, firstReader.revisions)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	p.Reader = secondReader
	second, err := read(p, secondReader.revisions)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if err := compare(first, second); err != nil {
		return zero, err
	}
	for path, revision := range firstReader.revisions {
		if other := secondReader.revisions[path]; revision != other {
			return zero, &Disagreement{"page.revision", revision, other}
		}
	}
	return second, nil
}

func (e Evidence) Playlist(ctx context.Context, id music.PlaylistID) (music.Snapshot, error) {
	return e.SourcePlaylist(ctx, id, PersonalPlaylist)
}

// SourcePlaylist uses the same two complete observations as a destination,
// with public and unfamiliar sources routed through the catalog first.
func (e Evidence) SourcePlaylist(ctx context.Context, id music.PlaylistID, route PlaylistRoute) (music.Snapshot, error) {
	var app Reader
	if route != PersonalPlaylist {
		if e.Catalog == nil {
			return music.Snapshot{}, ErrAccess
		}
		var err error
		app, err = e.Catalog(ctx)
		if err != nil {
			return music.Snapshot{}, err
		}
	}
	return matchingReads(ctx, e.Personal, func(p Personal, revisions map[string]string) (music.Snapshot, error) {
		rs := PlaylistReaders{Personal: func(context.Context) (Reader, error) { return p, nil }}
		if app != nil {
			rs.App = revisionReader{app, revisions}
		}
		s, err := Snapshot(ctx, rs, id, route)
		if err != nil {
			return music.Snapshot{}, err
		}
		seen := map[music.ItemID]bool{}
		for _, entry := range s.Entries {
			if entry.Resource.Type == "" || entry.Resource.ID == "" || entry.ItemID == "" || seen[entry.ItemID] {
				return music.Snapshot{}, ErrIdentity
			}
			seen[entry.ItemID] = true
		}
		return s, nil
	}, comparePlaylist)
}

func comparePlaylist(a, b music.Snapshot) error {
	for _, d := range []Disagreement{
		{"id", a.ID, b.ID}, {"name", a.Name, b.Name}, {"description", a.Description, b.Description},
		{"ownerId", a.OwnerID, b.OwnerID}, {"owner", a.Owner, b.Owner}, {"playlistType", a.PlaylistType, b.PlaylistType},
		{"visibility", a.Visibility, b.Visibility}, {"revision", a.Revision, b.Revision}, {"link", a.Link, b.Link},
		{"entryCount", len(a.Entries), len(b.Entries)},
	} {
		if !reflect.DeepEqual(d.first, d.second) {
			return &d
		}
	}
	for i, x := range a.Entries {
		y := b.Entries[i]
		if x.Resource != y.Resource {
			return &Disagreement{fmt.Sprintf("entries[%d].resource", i+1), x.Resource, y.Resource}
		}
		if x.ItemID != y.ItemID {
			return &Disagreement{fmt.Sprintf("entries[%d].entryId", i+1), x.ItemID, y.ItemID}
		}
		if !x.Equal(y) {
			return &Disagreement{fmt.Sprintf("entries[%d].details", i+1), x, y}
		}
	}
	return nil
}

// Owned includes every playlist, so a successful empty result proves observed
// absence.
func (e Evidence) Owned(ctx context.Context) ([]music.ResourceKey, error) {
	return e.directory(ctx, Personal.Owned)
}

// Favorites uses raw references, without directory deduplication.
func (e Evidence) Favorites(ctx context.Context, kind string) ([]music.ResourceKey, error) {
	return e.directory(ctx, func(p Personal, ctx context.Context) ([]Resource, error) { return p.Favorites(ctx, kind) })
}

func (e Evidence) directory(ctx context.Context, read func(Personal, context.Context) ([]Resource, error)) ([]music.ResourceKey, error) {
	rows, err := matching(ctx, e.Personal, func(p Personal) ([]Resource, error) {
		rows, err := read(p, ctx)
		if err != nil {
			return nil, err
		}
		seen := map[music.ResourceKey]bool{}
		for _, r := range rows {
			if seen[r.Key] {
				return nil, ErrIdentity
			}
			seen[r.Key] = true
		}
		return rows, nil
	}, compareDirectory)
	if err != nil {
		return nil, err
	}
	keys := make([]music.ResourceKey, len(rows))
	for i, r := range rows {
		keys[i] = r.Key
	}
	return keys, nil
}

func compareDirectory(a, b []Resource) error {
	if len(a) != len(b) {
		return &Disagreement{"membership.count", len(a), len(b)}
	}
	for i, x := range a {
		y := b[i]
		if x.Key != y.Key {
			return &Disagreement{fmt.Sprintf("membership[%d]", i+1), x.Key, y.Key}
		}
		if x.Revision != y.Revision {
			return &Disagreement{fmt.Sprintf("membership[%d].revision", i+1), x.Revision, y.Revision}
		}
		if x.OwnerID != y.OwnerID {
			return &Disagreement{fmt.Sprintf("membership[%d].ownerId", i+1), x.OwnerID, y.OwnerID}
		}
	}
	return nil
}

// Named resolves an edit target only after matching complete directories.
func (e Evidence) Named(ctx context.Context, name string) ([]Resource, error) {
	return matching(ctx, e.Personal, func(p Personal) ([]Resource, error) { return p.Named(ctx, name) }, compareDirectory)
}

// Eligibility resolves only the reviewed track under the current account
// country. Never substitute an alternative during approval.
func (e Evidence) Eligibility(ctx context.Context, key music.ResourceKey) (music.Track, error) {
	if key.Type != music.Tracks {
		return music.Track{}, ErrIdentity
	}
	if e.Catalog == nil {
		return music.Track{}, ErrAccess
	}
	reader, err := e.Catalog(ctx)
	if err != nil {
		return music.Track{}, err
	}
	return matching(ctx, Personal{Reader: reader, AccountID: e.Personal.AccountID}, func(p Personal) (music.Track, error) {
		r, err := Resolve(ctx, PlaylistReaders{App: p.Reader}, key, PlaylistByID)
		if err != nil {
			return music.Track{}, err
		}
		return *r.Track, nil
	}, func(a, b music.Track) error {
		if a.Region != b.Region {
			return &Disagreement{"country", a.Region, b.Region}
		}
		if a.Availability != b.Availability {
			return &Disagreement{"availability", a.Availability, b.Availability}
		}
		return nil
	})
}
