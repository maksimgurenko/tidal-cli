package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/session"
)

// TestT45CatalogSmoke rehearses the signed-out part of T52. The catalog
// fixture checks the app grant, bearer, method and country on every read.
func TestT45CatalogSmoke(t *testing.T) {
	catalogProbes(t, "")
}

// T46 repeats the same probes using a profile signed in through the mock issuer.
func catalogProbes(t *testing.T, signedInProfile string) {
	const (
		artist   = `{"type":"artists","id":"7","attributes":{"name":"Ida Vale"}}`
		album    = `{"type":"albums","id":"31","attributes":{"title":"Daylight"}}`
		playlist = `{"type":"playlists","id":"p7","attributes":{"name":"Gym","playlistType":"EDITORIAL"}}`
		code     = "USABC2400001"
		yes      = `{"type":"tracks","id":"101","attributes":{"title":"Run","isrc":"USABC2400001","duration":"PT4M","bpm":138,"key":"C","keyScale":"minor","toneTags":["happy"]},"relationships":{"usageRules":{"data":{"type":"usageRules","id":"yes"}}}}`
		no       = `{"type":"tracks","id":"109","attributes":{"title":"Run","isrc":"USABC2400001"},"relationships":{"usageRules":{"data":{"type":"usageRules","id":"no"}}}}`
		rules    = `"included":[{"type":"usageRules","id":"yes","attributes":{"countryCode":"MX","validFrom":"2026-12-25T12:00:00Z","subscription":["STREAM"]}},{"type":"usageRules","id":"no","attributes":{"countryCode":"MX","subscription":[]}}]`
		pair     = `{"data":[` + yes + `,` + no + `],` + rules + `}`
	)
	type read struct{ path, filter, value, include, body string }
	expected := make(chan read, 2)
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case want := <-expected:
			q := r.URL.Query()
			wrongFilter := want.filter != "" && !slices.Equal(q[want.filter], strings.Split(want.value, ","))
			missingInclude := want.include != "" && !slices.Contains(q["include"], want.include)
			if r.URL.Path != "/v2/"+want.path || wrongFilter || missingInclude {
				t.Error("unexpected catalog path, filter or include for", want.path)
				w.WriteHeader(400)
				return
			}
			for key := range q {
				if key != "countryCode" && key != "include" && key != want.filter {
					t.Error("unexpected catalog parameter")
					w.WriteHeader(400)
					return
				}
			}
			io.WriteString(w, want.body)
		default:
			t.Error("unexpected catalog read")
			w.WriteHeader(400)
		}
	})
	if signedInProfile != "" {
		f.profile = signedInProfile
	}
	t.Setenv("XDG_STATE_HOME", f.profile)
	rt, err := fixtureRuntime(f.profile, f.server.URL, f.now)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.HTTP.CloseIdleConnections()
	if signedInProfile == "" {
		_, diag := f.run(t, 3, "search", "track", "Run")
		if !strings.Contains(diag, "tidal auth setup --help") {
			t.Fatal("missing setup guidance")
		}
		f.setup(t)
		if secret, err := rt.Secrets.Get(session.AppService, "demo"); err != nil || secret != fakeAppSecret {
			t.Fatal("missing fake keyring entry")
		}
		lockedRT := *rt
		lockedRT.Secrets = locked{}
		var out, stderr bytes.Buffer
		exit := run(t.Context(), &lockedRT, cli.Streams{Out: &out, Err: &stderr}, strings.Fields("search track Run"))
		if exit != 3 || out.Len() != 0 || !strings.Contains(stderr.String(), "Unlock Linux Secret Service") || strings.Contains(stderr.String(), fakeAppSecret) || strings.Contains(stderr.String(), fakeAppToken) {
			t.Fatal("locked keyring must give safe unlock guidance")
		}
	}
	isrc := read{"tracks", "filter[isrc]", code, "usageRules", pair}
	for _, tc := range []struct {
		args, kind string
		reads      []read
		rows       []cli.Row
	}{
		{"search track Run", "track",
			[]read{{"searchResults", "filter[query]", "Run", "tracks", runTracks}},
			[]cli.Row{{"id": "101", "title": "Run", "albumId": "31"}, {"id": "102", "title": "Run", "albumId": "32"}},
		},
		{"search artist Ida", "artist",
			[]read{{"searchResults", "filter[query]", "Ida", "artists", t45Hit("artists", "7", artist)}},
			[]cli.Row{{"id": "7", "name": "Ida Vale"}},
		},
		{"search album Daylight", "album",
			[]read{{"searchResults", "filter[query]", "Daylight", "albums", t45Hit("albums", "31", album)}},
			[]cli.Row{{"id": "31", "title": "Daylight"}},
		},
		{"search playlist Gym", "playlist",
			[]read{{"searchResults", "filter[query]", "Gym", "playlists", t45Hit("playlists", "p7", playlist)}},
			[]cli.Row{{"id": "p7", "name": "Gym"}},
		},
		{"suggest Id", "suggestion",
			[]read{{"searchSuggestions", "filter[query]", "Id", "directHits", `{"data":[{"type":"searchSuggestions","id":"s","attributes":{"suggestions":[{"query":"Ida"}]},"relationships":{"directHits":{"data":[{"type":"artists","id":"7"}]}}}],"included":[` + artist + `]}`}},
			[]cli.Row{{"text": "Ida", "ref": nil}, {"text": "Ida Vale", "ref": "artist:7"}},
		},
		{"show artist:7", "artist",
			[]read{{"artists/7", "", "", "", `{"data":` + artist + `}`}},
			[]cli.Row{{"id": "7"}},
		},
		{"show album:31", "album",
			[]read{{"albums/31", "", "", "", `{"data":` + album + `}`}},
			[]cli.Row{{"id": "31"}},
		},
		{"show https://tidal.com/playlist/p7", "playlist",
			[]read{{"playlists/p7", "", "", "", `{"data":` + playlist + `}`}},
			[]cli.Row{{"id": "p7"}},
		},
		{"show track:101", "track",
			[]read{{"tracks/101", "", "", "usageRules", `{"data":` + yes + `,` + rules + `}`}},
			[]cli.Row{{"id": "101", "region": "MX", "availability": "available", "duration": 240.0, "bpm": 138.0, "key": "C", "scale": "minor", "moods": []any{"happy"}}},
		},
		{"show track:103 track:101", "track",
			[]read{{"tracks/103", "", "", "usageRules", drift}, {"tracks/101", "", "", "usageRules", `{"data":` + yes + `,` + rules + `}`}},
			[]cli.Row{{"id": "103", "title": "Drift", "availability": nil, "bpm": nil}, {"id": "101", "availability": "available"}},
		},
		{"search track --isrc " + code, "track",
			[]read{isrc},
			[]cli.Row{{"id": "101", "isrc": code, "availability": "available"}, {"id": "109", "isrc": code, "availability": "unavailable"}},
		},
		{"show track:109", "track",
			[]read{{"tracks/109", "", "", "usageRules", `{"data":` + no + `,` + rules + `}`}, isrc},
			[]cli.Row{{"id": "109", "isrc": code, "region": "MX", "availability": "unavailable", "alternatives": []any{"101"}, "bpm": nil, "key": nil, "scale": nil, "moods": nil, "duration": nil}},
		},
	} {
		t.Run(tc.args, func(t *testing.T) {
			for _, req := range tc.reads {
				expected <- req
			}
			defer func() {
				for len(expected) > 0 {
					t.Error("missing request", (<-expected).path)
				}
			}()
			args := strings.Fields(tc.args)
			var result cli.Result
			if args[0] == "show" {
				data, _ := f.run(t, 0, append(args, "--json")...)
				result = showResult(t, data, tc.kind, len(tc.rows))
			} else {
				result = f.page(t, tc.kind, args...)
				if result.Page.Next != nil {
					t.Fatal("unexpected continuation")
				}
			}
			if result.Status != "ok" || len(result.Data) != len(tc.rows) {
				t.Fatal("wrong status or number of rows")
			}
			for i, row := range tc.rows {
				for field, want := range row {
					if got, ok := result.Data[i][field]; !ok || !reflect.DeepEqual(got, want) {
						t.Errorf("row %d %s got %v want %v", i, field, got, want)
					}
				}
			}
		})
	}
	// Multi-input show resolves individual references. Probe the distinct
	// filter[id] operation through the same catalog reader independently.
	// The service can return the requested set in either order. Preserve
	// response order and bind each subscription rule to the track ID.
	for _, tc := range []struct {
		name, body string
		order      [2]string
	}{
		{"batch", pair, [2]string{"101", "109"}},
		{"batch reversed", `{"data":[` + no + `,` + yes + `],` + rules + `}`, [2]string{"109", "101"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expected <- read{"tracks", "filter[id]", "101,109", "usageRules", tc.body}
			reader, err := catalogReader(t.Context(), rt)
			if err != nil {
				t.Fatal(err)
			}
			result, err := library.Read(t.Context(), reader, library.Query{Path: "/v2/tracks", Params: url.Values{"filter[id]": {"101", "109"}}, Include: []string{"usageRules"}}, library.Options{All: true})
			if err != nil || !result.Complete || len(result.Rows) != 2 || len(expected) != 0 {
				t.Fatal("invalid batch response", err)
			}
			rights := map[string]music.Availability{"101": music.Available, "109": music.Unavailable}
			for i, row := range result.Rows {
				if row.Key.ID != tc.order[i] || row.Track == nil || row.Track.Availability != rights[row.Key.ID] {
					t.Errorf("row %d expected track %s with its own rights", i, tc.order[i])
				}
			}
		})
	}
	checkPrivate(t, rt)
}

func t45Hit(kind, id, details string) string {
	return fmt.Sprintf(`{"data":[{"type":"searchResults","id":"q","relationships":{%q:{"data":[{"type":%q,"id":%q}]}}}],"included":[%s]}`, kind, kind, id, details)
}
