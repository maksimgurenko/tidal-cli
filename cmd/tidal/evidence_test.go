package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/store"
)

func evidenceFixture(t *testing.T, serve http.HandlerFunc) library.Evidence {
	t.Helper()
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || r.Header.Get("Cache-Control") != "no-cache, no-store" {
			t.Error("expected uncached personal GET")
			w.WriteHeader(403)
			return
		}
		serve(w, r)
	}, "playlists.read", "collection.read")
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	e, me, err := writeEvidence(t.Context(), rt, p, "playlists.read", "collection.read")
	if err != nil || me.AccountID != "u1" {
		t.Fatal(me, err)
	}
	return e
}

func TestJ12D05PlaylistEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		failAt int32
		swap   bool
		calls  int32
	}{
		{"stable repeats", 0, false, 6}, {"swap", 0, true, 6}, {"interrupted first", 3, false, 3}, {"interrupted second", 6, false, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			var swapped atomic.Bool
			e := evidenceFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				page := (n - 1) % 3
				cursor := r.URL.Query().Get("page[cursor]")
				if page == 0 {
					if r.URL.Path != "/v2/playlists/p7" || cursor != "" {
						t.Error(r.URL)
					}
					fmt.Fprint(w, playlistMeta)
					return
				}
				if r.URL.Path != "/v2/playlists/p7/relationships/items" {
					t.Error(r.URL)
				}
				if page == 1 {
					if cursor != "" {
						t.Error(r.URL)
					}
					a, b := "first", "second"
					if swapped.Load() {
						a, b = b, a
					}
					fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":%q}},{"type":"tracks","id":"101","meta":{"itemId":%q}}],"links":{"next":"?page[cursor]=two"},"meta":{"total":3}}`, a, b)
					return
				}
				if cursor != "two" {
					t.Error(r.URL)
				}
				if n == tc.failAt {
					w.WriteHeader(503)
					return
				}
				swapped.Store(tc.swap)
				fmt.Fprint(w, `{"data":[{"type":"videos","id":"101","meta":{"itemId":"third"}}],"meta":{"total":3}}`)
			})
			s, err := e.Playlist(t.Context(), "p7")
			if calls.Load() != tc.calls {
				t.Fatal(calls.Load(), err)
			}
			var d *library.Disagreement
			switch {
			case tc.swap:
				if !errors.As(err, &d) || s.ID != "" {
					t.Fatal(s, err)
				}
				f, a, b := d.Difference()
				if f != "entries[1].entryId" || a != music.ItemID("first") || b != music.ItemID("second") {
					t.Fatal(f, a, b)
				}
			case tc.failAt != 0:
				if err == nil || errors.As(err, &d) || s.ID != "" || s.Entries != nil {
					t.Fatal(s, err)
				}
			default:
				if err != nil || len(s.Entries) != 3 || s.Entries[2].Resource.Type != "videos" {
					t.Fatal(s, err)
				}
			}
		})
	}
}

func TestJ12OwnedAndFavoriteEvidence(t *testing.T) {
	for _, kind := range []string{"playlists", "tracks"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			e := evidenceFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				q := r.URL.Query()
				if kind == "playlists" {
					if r.URL.Path != "/v2/playlists" || q.Get("filter[owners.id]") != "me" {
						t.Error(r.URL)
					}
				} else if r.URL.Path != "/v2/userCollectionTracks/me/relationships/items" {
					t.Error(r.URL)
				}
				if n%2 == 1 {
					if q.Get("page[cursor]") != "" {
						t.Error(r.URL)
					}
					fmt.Fprintf(w, `{"data":[{"type":%q,"id":"a"}],"links":{"next":"?page[cursor]=two"}}`, kind)
					return
				}
				if q.Get("page[cursor]") != "two" {
					t.Error(r.URL)
				}
				id := "b"
				if n == 4 {
					id = "c"
				}
				fmt.Fprintf(w, `{"data":[{"type":%q,"id":%q}]}`, kind, id)
			})
			read := e.Owned
			if kind == "tracks" {
				read = func(ctx context.Context) ([]music.ResourceKey, error) { return e.Favorites(ctx, "track") }
			}
			rows, err := read(t.Context())
			var d *library.Disagreement
			if rows != nil || !errors.As(err, &d) || calls.Load() != 4 {
				t.Fatal(rows, err, calls.Load())
			}
			f, a, b := d.Difference()
			if f != "membership[2]" || a != (music.ResourceKey{Type: kind, ID: "b"}) || b != (music.ResourceKey{Type: kind, ID: "c"}) {
				t.Fatal(f, a, b)
			}
			rows, err = read(t.Context())
			if err != nil || len(rows) != 2 || rows[1].ID != "b" || calls.Load() != 8 {
				t.Fatal(rows, err, calls.Load())
			}
		})
	}
}
