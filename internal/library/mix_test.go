package library

import (
	"context"
	"errors"
	"testing"

	"tidal-cli/internal/music"
)

type mixStub struct {
	account string
	page    func(Query, string) (Page, error)
}

func (s mixStub) Binding() string { return s.account }
func (s mixStub) ReadPage(_ context.Context, q Query, link string) (Page, error) {
	return s.page(q, link)
}

func TestC07MixResolution(t *testing.T) {
	daily := Resource{Key: music.ResourceKey{Type: music.Playlists, ID: "m1"}}
	r := mixStub{account: "u1", page: func(q Query, link string) (Page, error) {
		if q.Path != "/v2/userDailyMixes/me/relationships/items" {
			t.Fatalf("unexpected path %s", q.Path)
		}
		if link == "" {
			return Page{Rows: []Resource{daily}, Next: "second"}, nil
		}
		if link != "second" {
			t.Fatalf("unexpected link %s", link)
		}
		return Page{}, ErrAccess
	}}
	if _, err := resolveMix(t.Context(), r, "daily"); !errors.Is(err, ErrAccess) {
		t.Fatalf("assumed unique on partial list: %v", err)
	}
	first, err := ListMixes(t.Context(), r, Options{Limit: 1})
	if err != nil || first.Next == "" {
		t.Fatal(first, err)
	}
	r.account = "u2"
	if _, err := ListMixes(t.Context(), r, Options{Limit: 1, Cursor: first.Next}); !errors.Is(err, ErrCursor) {
		t.Fatal(err)
	}
}

func TestC07MixDirectoryType(t *testing.T) {
	r := mixStub{page: func(q Query, link string) (Page, error) {
		return Page{Rows: []Resource{{Key: music.ResourceKey{Type: music.Tracks, ID: "x"}}}}, nil
	}}
	if _, err := resolveMix(t.Context(), r, "daily"); !errors.Is(err, ErrPage) {
		t.Fatal(err)
	}
}
