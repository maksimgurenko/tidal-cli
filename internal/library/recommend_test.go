package library

import (
	"errors"
	"slices"
	"testing"

	"tidal-cli/internal/music"
)

func TestC10C11C13CombinedCursor(t *testing.T) {
	var calls []string
	var change string
	track := func(id music.TrackID) Resource {
		tr := &music.Track{ID: id}
		return Resource{Key: tr.ResourceKey(), Track: tr}
	}
	playlist := music.ResourceKey{Type: music.Playlists, ID: "p"}
	reader := mixStub{account: "MX", page: func(q Query, link string) (Page, error) {
		calls = append(calls, q.Path+link)
		switch calls[len(calls)-1] {
		case "/v2/playlists/p":
			return Page{Rows: []Resource{{Key: playlist}}}, nil
		case "/v2/playlists/p/relationships/items":
			return Page{Rows: []Resource{track("A"), {Key: music.ResourceKey{Type: music.Videos, ID: "V"}}}, Next: "?2"}, nil
		case "/v2/playlists/p/relationships/items?2":
			rows := []Resource{track("B"), track("A")}
			if change == "expansion" {
				rows = append(rows, track("C"))
			}
			return Page{Rows: rows}, nil
		case "/v2/tracks/A/relationships/similarTracks":
			rows := []Resource{track("B"), track("X"), track("X"), track("Y")}
			if change == "order" {
				slices.Reverse(rows)
			}
			return Page{Rows: rows}, nil
		case "/v2/tracks/B/relationships/similarTracks":
			return Page{Rows: []Resource{track("A"), track("Z")}, Next: "?2"}, nil
		case "/v2/tracks/B/relationships/similarTracks?2":
			switch change {
			case "credits":
				return Page{}, nil
			case "failure":
				return Page{}, ErrAccess
			}
			return Page{Rows: []Resource{track("X")}}, nil
		case "/v2/tracks/C/relationships/similarTracks":
			return Page{}, nil
		default:
			t.Fatal(calls)
			return Page{}, ErrPage
		}
	}}
	inputs := []RecommendationSeed{{Key: track("A").Key}, {Key: playlist}, {Key: track("B").Key}}
	get := func(cursor string) (Result, error) {
		return Recommend(t.Context(), PlaylistReaders{App: reader}, inputs, nil, Options{Limit: 1, Cursor: cursor})
	}
	first, err := get("")
	if err != nil || !first.Complete || len(first.Rows) != 1 || first.Rows[0].Track.ID != "X" || !slices.Equal(first.Rows[0].Seeds, []string{"track:A", "track:B"}) || first.Next == "" {
		t.Fatal(first, err)
	}
	if !slices.Equal(calls, []string{"/v2/playlists/p", "/v2/playlists/p/relationships/items", "/v2/playlists/p/relationships/items?2", "/v2/tracks/A/relationships/similarTracks", "/v2/tracks/B/relationships/similarTracks", "/v2/tracks/B/relationships/similarTracks?2"}) {
		t.Fatal(calls)
	}
	full, err := RankRecommendations(t.Context(), reader, []music.TrackID{"A", "B", "A"}, nil)
	if err != nil || len(full.Rows) != 3 || !slices.Equal(full.Rows[0].Seeds, first.Rows[0].Seeds) || full.Rows[1].Track.ID != "Y" || full.Rows[2].Track.ID != "Z" {
		t.Fatal(full, err)
	}
	for _, change = range []string{"credits", "order", "expansion", "country", "inputs", "failure"} {
		inputs = inputs[:3]
		reader.account = "MX"
		if change == "country" {
			reader.account = "US"
		}
		if change == "inputs" {
			inputs = inputs[:2]
		}
		next, err := get(first.Next)
		if next.Complete || next.Next != "" || len(next.Rows) != 0 {
			t.Fatal(change, next)
		}
		if change == "failure" {
			if !errors.Is(err, ErrAccess) || len(next.Issues) != 1 || next.Issues[0].Input != "track:B" {
				t.Fatal(next, err)
			}
		} else if !errors.Is(err, ErrRankingChanged) {
			t.Fatal(change, err)
		}
	}
}
