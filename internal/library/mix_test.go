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

func TestMixRevisionsAreScopedToKind(t *testing.T) {
	changed := false
	r := mixStub{page: func(q Query, link string) (Page, error) {
		p := Page{Revision: q.Path, Rows: []Resource{{Key: music.ResourceKey{Type: music.Playlists, ID: q.Path + link}}}}
		if q.Path == "/v2/userDailyMixes/me/relationships/items" {
			if link == "" {
				p.Next = "more"
			} else if changed {
				p.Revision = "changed"
			}
		}
		return p, nil
	}}
	first, err := ListMixes(t.Context(), r, Options{Limit: 2})
	if err != nil || len(first.Rows) != 2 || first.Next == "" {
		t.Fatal(first, err)
	}
	rest, err := ListMixes(t.Context(), r, Options{Limit: 2, Cursor: first.Next})
	if err != nil || len(rest.Rows) != 2 || rest.Rows[0].MixType != "discovery" || rest.Rows[1].MixType != "new-release" {
		t.Fatal(rest, err)
	}
	id := rest.Rows[1].Key.ID
	if got, err := resolveMix(t.Context(), r, id); err != nil || got != id {
		t.Fatal(got, err)
	}
	changed = true
	if _, err := ListMixes(t.Context(), r, Options{All: true}); !errors.Is(err, ErrPage) {
		t.Fatal(err)
	}
}
