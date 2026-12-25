package tidal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

func TestD04D05PersonalSnapshot(t *testing.T) {
	for _, broken := range []bool{false, true} {
		r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v2/playlists/opaque":
				fmt.Fprint(w, `{"data":{"type":"playlists","id":"opaque","attributes":{"name":"Gym","description":"","lastModifiedAt":"rev"},"relationships":{"owners":{"data":[{"type":"users","id":"u"}]}}},"included":[{"type":"users","id":"u","attributes":{"username":"Demo"}}]}`)
			case "/v2/playlists/opaque/relationships/items":
				if r.URL.Query().Get("page[cursor]") == "" {
					fmt.Fprint(w, `{"data":[{"type":"tracks","id":"1","meta":{"itemId":"a"}},{"type":"videos","id":"1","meta":{"itemId":"b"}}],"included":[{"type":"videos","id":"1","attributes":{"title":"Clip"}}],"links":{"next":"?page[cursor]=two"}}`)
				} else if broken {
					w.WriteHeader(503)
				} else {
					fmt.Fprint(w, `{"data":[{"type":"tracks","id":"1","meta":{"itemId":"c"}},{"type":"future","id":"2","meta":{"accessLimitation":"limited"}}]}`)
				}
			default:
				t.Error(r.URL)
			}
		})
		readers := library.PlaylistReaders{Personal: func(context.Context) (library.Reader, error) { return r, nil }}
		s, err := library.Snapshot(t.Context(), readers, "opaque", library.PersonalPlaylist)
		if calls.Load() != 3 {
			t.Fatal(calls.Load())
		}
		if broken {
			if err == nil || s.Entries != nil || s.ID != "" {
				t.Fatal(s, err)
			}
			continue
		}
		if err != nil || s.ID != "opaque" || s.Name != "Gym" || s.OwnerID != "u" || s.Owner != "Demo" || s.Description == nil || *s.Description != "" || s.Revision != "rev" || len(s.Entries) != 4 {
			t.Fatal(s, err)
		}
		for i, e := range s.Entries {
			if e.Position != i+1 || e.PlaylistID != s.ID || e.ItemID != []music.ItemID{"a", "b", "c", ""}[i] {
				t.Fatal(e)
			}
		}
		a, b, c, d := s.Entries[0], s.Entries[1], s.Entries[2], s.Entries[3]
		if a.Track.ID != "1" || b.Other.Title != "Clip" || b.Resource.Type != music.Videos || c.Resource != a.Resource || d.Resource.Type != "future" || d.AccessLimitation != "limited" {
			t.Fatal(s)
		}
	}
}

func TestD08PlaylistRouting(t *testing.T) {
	const restricted = `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`
	user, userCalls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/playlists/private" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"data":{"type":"playlists","id":"private"}}`)
	})
	app, appCalls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/playlists/private":
			w.WriteHeader(403)
			fmt.Fprint(w, restricted)
		case "/v2/playlists/public":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"public"}}`)
		case "/v2/playlists/public/relationships/items":
			w.WriteHeader(403)
			fmt.Fprint(w, restricted)
		default:
			t.Error(r.URL)
		}
	})
	rs := library.PlaylistReaders{App: app, Personal: func(context.Context) (library.Reader, error) { return user, nil }}
	for _, id := range []music.PlaylistID{"public", "private", "public"} {
		p, err := rs.Open(t.Context(), id, library.PlaylistByID)
		if err != nil || p.Metadata.Key.ID != string(id) {
			t.Fatal(p, err)
		}
		if id == "public" {
			if _, err = library.Browse(t.Context(), p, "", library.Options{All: true}); !errors.Is(err, library.ErrAccess) {
				t.Fatal(err)
			}
		}
	}
	if _, err := rs.Open(t.Context(), "private", library.PublicPlaylist); !errors.Is(err, library.ErrAccess) {
		t.Fatal(err)
	}
	if appCalls.Load() != 6 || userCalls.Load() != 1 {
		t.Fatal(appCalls.Load(), userCalls.Load())
	}
	for _, code := range []int{401, 403, 404, 429, 503} {
		r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			if code == 403 {
				fmt.Fprint(w, `{"errors":[{"status":"403","detail":"PLAYLIST_RESTRICTED"}]}`)
			} else {
				fmt.Fprint(w, restricted)
			}
		})
		rs.App = r
		if _, err := rs.Open(t.Context(), "private", library.PlaylistByID); err == nil || calls.Load() != 1 || userCalls.Load() != 1 {
			t.Fatal(code, err)
		}
	}
}
