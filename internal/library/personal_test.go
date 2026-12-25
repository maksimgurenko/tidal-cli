package library

import (
	"context"
	"errors"
	"testing"

	"tidal-cli/internal/music"
)

type brokenPersonal struct{}

func (brokenPersonal) Binding() string { return "fixture" }
func (brokenPersonal) ReadPage(_ context.Context, q Query, link string) (Page, error) {
	if link != "" {
		return Page{}, ErrAccess
	}
	kind := music.Playlists
	if q.Source == "collection:track" {
		kind = music.Tracks
	}
	return Page{Rows: []Resource{{Key: music.ResourceKey{Type: kind, ID: "a"}}}, Next: "two"}, nil
}

func TestD01F01RequiredPersonalReads(t *testing.T) {
	p := Personal{Reader: brokenPersonal{}, AccountID: "one"}
	if rows, err := p.Owned(t.Context()); rows != nil || !errors.Is(err, ErrAccess) {
		t.Fatal(rows, err)
	}
	if rows, err := p.Favorites(t.Context(), "track"); rows != nil || !errors.Is(err, ErrAccess) {
		t.Fatal(rows, err)
	}
	page, err := p.Playlists(t.Context(), "owned", "", Options{All: true})
	if !errors.Is(err, ErrAccess) || page.Complete || len(page.Rows) != 1 || page.Next == "" {
		t.Fatal(page, err)
	}
}
