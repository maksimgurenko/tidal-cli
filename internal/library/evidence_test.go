package library

import (
	"context"
	"errors"
	"strings"
	"testing"

	"tidal-cli/internal/music"
)

type evidencePages struct {
	count  int
	change func(*Page, *Page)
	items  Page
}

func (r *evidencePages) Binding() string { return "fixture" }

func (r *evidencePages) ReadPage(_ context.Context, q Query, _ string) (Page, error) {
	if strings.HasSuffix(q.Path, "/relationships/items") {
		return r.items, nil
	}
	r.count++
	meta := Page{Rows: []Resource{{Key: music.ResourceKey{Type: music.Playlists, ID: "p"}, Name: "Gym", Revision: "1"}}}
	r.items = Page{Rows: []Resource{
		{Key: music.ResourceKey{Type: music.Tracks, ID: "a"}, ItemID: "x"},
		{Key: music.ResourceKey{Type: music.Tracks, ID: "a"}, ItemID: "y"},
	}}
	if r.count == 2 {
		r.change(&meta, &r.items)
	}
	return meta, nil
}

func TestJ12J05J09IndependentEvidence(t *testing.T) {
	for _, tc := range []struct {
		field  string
		change func(*Page, *Page)
	}{
		{"revision", func(m, p *Page) { m.Rows[0].Revision = "2" }},
		{"description", func(m, p *Page) { empty := ""; m.Rows[0].Description = &empty }},
		{"name", func(m, p *Page) { m.Rows[0].Name = "private name" }},
		{"visibility", func(m, p *Page) { m.Rows[0].Visibility = "PUBLIC" }},
		{"ownerId", func(m, p *Page) { m.Rows[0].OwnerID = "other" }},
		{"entries[1].resource", func(m, p *Page) { p.Rows[0].Key.Type = music.Videos }},
		{"entryCount", func(m, p *Page) { p.Rows = p.Rows[:1] }},
		{"page.revision", func(m, p *Page) { p.Revision = "2" }},
		{"missing", func(m, p *Page) { p.Rows[1].ItemID = "" }},
		{"duplicate", func(m, p *Page) { p.Rows[1].ItemID = "x" }},
		{"missing resource", func(m, p *Page) { p.Rows[1].Key.ID = "" }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			r := &evidencePages{change: tc.change}
			e := Evidence{Personal: Personal{Reader: r, AccountID: "u"}}
			result, err := e.Playlist(t.Context(), "p")
			if err == nil || result.ID != "" || r.count != 2 || strings.Contains(err.Error(), "private name") {
				t.Fatal(result, r.count, err)
			}
			if strings.HasPrefix(tc.field, "missing") || tc.field == "duplicate" {
				if !errors.Is(err, ErrIdentity) {
					t.Fatal(err)
				}
				return
			}
			var d interface{ Difference() (string, any, any) }
			if !errors.As(err, &d) {
				t.Fatal(err)
			}
			if f, _, _ := d.Difference(); f != tc.field {
				t.Fatal(f)
			}
		})
	}
}

type ownedPages struct{ rows []Resource }

func (r ownedPages) Binding() string { return "fixture" }

func (r ownedPages) ReadPage(context.Context, Query, string) (Page, error) {
	return Page{Rows: r.rows}, nil
}

func TestJ12DeletionRequiresCompleteUniqueOwnedIDs(t *testing.T) {
	row := Resource{Key: music.ResourceKey{Type: music.Playlists, ID: "p"}}
	for _, tc := range []struct {
		reader Reader
		want   error
	}{
		{ownedPages{}, nil},
		{ownedPages{rows: []Resource{row, row}}, ErrIdentity},
		{brokenPersonal{}, ErrAccess},
	} {
		e := Evidence{Personal: Personal{Reader: tc.reader, AccountID: "u"}}
		keys, err := e.Owned(t.Context())
		if !errors.Is(err, tc.want) || (keys == nil) != (err != nil) || len(keys) != 0 {
			t.Fatal(keys, err)
		}
	}
}

func TestCompletePlaylistTotals(t *testing.T) {
	for _, tc := range []struct {
		entries, tracks *int
		valid           bool
	}{
		{nil, nil, true}, {new(3), new(2), true}, {new(0), nil, false}, {nil, new(0), false}, {new(2), new(2), false}, {new(3), new(3), false},
	} {
		reader := mixStub{page: func(q Query, link string) (Page, error) {
			if q.Path == "/v2/playlists/p" {
				return Page{Rows: []Resource{{Key: music.ResourceKey{Type: music.Playlists, ID: "p"}, EntryCount: tc.entries, TrackCount: tc.tracks}}}, nil
			}
			if link == "last" {
				return Page{Rows: []Resource{{Key: music.ResourceKey{Type: music.Videos, ID: "a"}, ItemID: "v"}}}, nil
			}
			key := music.ResourceKey{Type: music.Tracks, ID: "a"}
			return Page{Rows: []Resource{{Key: key, ItemID: "x"}, {Key: key, ItemID: "y"}}, Next: "last"}, nil
		}}
		evidence := Evidence{Personal: Personal{Reader: reader, AccountID: "u"}}
		snapshot, err := evidence.Playlist(t.Context(), "p")
		if tc.valid && (err != nil || len(snapshot.Entries) != 3) || !tc.valid && (!errors.Is(err, ErrPage) || snapshot.ID != "") {
			t.Fatal(tc, snapshot, err)
		}
	}
}
