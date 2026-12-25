package library

import (
	"errors"
	"fmt"
	"testing"

	"tidal-cli/internal/music"
)

func TestC01SimilarLimitAndCoverage(t *testing.T) {
	seed := music.ResourceKey{Type: music.Tracks, ID: "s"}
	r := mixStub{page: func(q Query, link string) (Page, error) {
		if q.Path != "/v2/tracks/s/relationships/similarTracks" {
			t.Fatal(q)
		}
		if link != "" {
			return Page{}, ErrAccess
		}
		p := Page{Next: "next"}
		for i := 1; i <= 21; i++ {
			track := &music.Track{ID: music.TrackID(fmt.Sprint(i))}
			p.Rows = append(p.Rows, Resource{Key: track.ResourceKey(), Track: track})
		}
		return p, nil
	}}
	first, err := Similar(t.Context(), r, seed, Options{})
	if err != nil || len(first.Rows) != 20 || first.Next == "" || !first.Complete || first.Rows[19].Position != 20 {
		t.Fatal(first, err)
	}
	rest, err := Similar(t.Context(), r, seed, Options{Cursor: first.Next})
	if !errors.Is(err, ErrAccess) || len(rest.Rows) != 1 || rest.Rows[0].Position != 21 || rest.Rows[0].Seeds[0] != "track:s" || rest.Complete || len(rest.Issues) != 1 || rest.Next == "" {
		t.Fatal(rest, err)
	}
}

func TestC04TrackPositions(t *testing.T) {
	r := mixStub{page: func(q Query, link string) (Page, error) {
		track := &music.Track{ID: "t"}
		row := Resource{Key: track.ResourceKey(), Track: track}
		return Page{Rows: []Resource{row, {Key: music.ResourceKey{Type: music.Videos, ID: "v"}}, row}}, nil
	}}
	all, err := AlbumTracks(t.Context(), r, "a", Options{All: true})
	if err != nil || len(all.Rows) != 2 || all.Rows[1].Position != 3 {
		t.Fatal(all, err)
	}
	if _, err := Similar(t.Context(), r, music.ResourceKey{Type: music.Artists, ID: "a"}, Options{}); !errors.Is(err, ErrPage) {
		t.Fatal(err)
	}
}
