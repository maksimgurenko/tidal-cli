package library

import (
	"testing"

	"tidal-cli/internal/music"
)

func TestB06ResolveExact(t *testing.T) {
	original := music.Track{ID: "1", ISRC: "USABC2400001", Availability: music.Unavailable}
	key := original.ResourceKey()
	row := Resource{Key: key, Track: &original}
	page := Page{Rows: []Resource{row}}
	calls := 0
	app := mixStub{page: func(q Query, link string) (Page, error) {
		calls++
		if q.Path != "/v2/tracks/1" || link != "" {
			t.Fatal(q, link)
		}
		return page, nil
	}}
	read := func() (Resource, error) { return Resolve(t.Context(), PlaylistReaders{App: app}, key, PlaylistByID) }
	got, err := read()
	if err != nil || !got.Track.Equal(original) || calls != 1 {
		t.Fatal(got, err, calls)
	}
	for _, bad := range []Page{
		{}, {Rows: []Resource{row, row}}, {Rows: []Resource{row}, Next: "unexpected"},
		{Rows: []Resource{{Key: key, Track: &music.Track{ID: "2"}}}},
		{Rows: []Resource{{Key: music.ResourceKey{Type: music.Albums, ID: "1"}}}},
	} {
		page = bad
		if _, err := read(); err != ErrPage {
			t.Fatal(bad, err)
		}
	}
}
