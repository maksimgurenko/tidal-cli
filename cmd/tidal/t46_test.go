package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

// K01-K03, K14, D04-D05. Each CLI invocation starts with only the shared
// temporary profile and fake Secret Service. No access token survives exit.
func TestT46CheckpointSmoke(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	redirect := "http://" + listener.Addr().String() + "/oauth/callback"
	listener.Close()

	var mu sync.Mutex
	var challenge url.Values
	var logins, refreshes, identities, shows, restrictions int
	var cursors []string
	scopes := []string{"user.read playlists.read", "user.read playlists.read collection.read", "user.read collection.read", "user.read collection.read"}
	directory := directoryFixture(t, "")
	favorites := selectionAPI(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/oauth2/token" {
			if r.Method != "POST" || r.ParseForm() != nil {
				t.Error("invalid token request")
				w.WriteHeader(400)
				return
			}
			switch r.PostForm.Get("grant_type") {
			case "authorization_code":
				if challenge == nil || !verifyCode(challenge, r.PostForm) {
					t.Error("invalid PKCE exchange")
					w.WriteHeader(400)
					return
				}
				fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"synthetic-grant-%d","scope":%q,"expires_in":3600}`, fixtureUserToken, logins, scopes[logins])
				challenge = nil
				logins++
			case "refresh_token":
				refreshes++
				if !r.PostForm.Has("client_id") {
					t.Error("missing client ID")
					w.WriteHeader(400)
					return
				}
				if logins == 2 {
					// The issuer may reorder the expanded grants between processes.
					scope := scopes[1]
					if refreshes%2 == 0 {
						scope = "collection.read user.read playlists.read"
					}
					fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600,"scope":%q}`, fixtureUserToken, scope)
					return
				}
				fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600}`, fixtureUserToken)
			case "client_credentials":
				if id, secret, ok := r.BasicAuth(); !ok || id != "demo" || secret != fakeAppSecret {
					t.Error("wrong app credentials")
					w.WriteHeader(401)
					return
				}
				fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600}`, fakeAppToken)
			default:
				t.Error("unexpected grant")
				w.WriteHeader(400)
			}
			return
		}
		if r.Method != "GET" {
			t.Error("unexpected mutation")
			w.WriteHeader(405)
			return
		}
		q := r.URL.Query()
		if r.URL.Path == "/authorize" {
			if logins >= len(scopes) || q.Get("scope") != scopes[logins] || q.Get("redirect_uri") != redirect {
				t.Error("incorrect registration or scope")
				w.WriteHeader(400)
				return
			}
			challenge = q
			// The simulated operator consents to exactly the checked read grants.
			http.Redirect(w, r, redirect+"?code=synthetic-code&state="+url.QueryEscape(q.Get("state")), 302)
			return
		}
		bearer := r.Header.Get("Authorization")
		if r.URL.Path == "/v2/playlists/p8" {
			if bearer != "Bearer "+fakeAppToken || q.Get("countryCode") != "MX" {
				t.Error("missing owner linkage must not trigger personal fallback")
			}
			io.WriteString(w, `{"data":{"type":"playlists","id":"p8","attributes":{"name":"Morning Gym"}}}`)
			return
		}
		if r.URL.Path == "/v2/playlists/p7" && bearer == "Bearer "+fakeAppToken && q.Get("countryCode") == "MX" {
			restrictions++
			w.WriteHeader(403)
			io.WriteString(w, `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`)
			return
		}
		if r.URL.Path == "/v2/searchResults" && bearer == "Bearer "+fakeAppToken && q.Get("countryCode") == "US" {
			io.WriteString(w, runTracks)
			return
		}
		if bearer != "Bearer "+fixtureUserToken {
			t.Error("missing personal credentials")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/v2/users/me" {
			identities++
			id := "u1"
			if logins == 3 {
				id = "u2"
			}
			fmt.Fprintf(w, `{"data":{"type":"users","id":%q,"attributes":{"country":"MX","username":"Demo"}}}`, id)
			return
		}
		switch r.URL.Path {
		case "/v2/playlists", "/v2/userCollectionPlaylists/me/relationships/items":
			directory(w, r)
			return
		case "/v2/userCollectionTracks/me/relationships/items":
			if q.Has("countryCode") {
				t.Error("country on collection")
			}
			favorites(w, r)
			return
		}
		if q.Get("countryCode") != "MX" {
			t.Error("missing account country")
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/v2/playlists/p7":
			shows++
			io.WriteString(w, playlistMeta)
		case "/v2/playlists/p7/relationships/items":
			cursor := q.Get("page[cursor]")
			cursors = append(cursors, cursor)
			switch cursor {
			case "":
				io.WriteString(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"a"}},{"type":"tracks","id":"102","meta":{"itemId":"b"}}],"links":{"next":"?page[cursor]=two"}}`)
			case "two":
				io.WriteString(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"c"}}]}`)
			default:
				t.Error("unexpected page")
				w.WriteHeader(400)
			}
		default:
			t.Error("unexpected read")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	f := catalogFixture{t.TempDir(), server, time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	interactive := func(want string, args ...string) {
		t.Helper()
		master, slave := terminals(t)
		cmd := fixtureCommand(t, f.profile, server, f.now, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer cmd.Process.Kill()
		if args[1] == "setup" {
			if !strings.Contains(readTerminal(t, master), "Client secret (hidden)") {
				t.Fatal("missing prompt")
			}
			if _, err := io.WriteString(master, fakeAppSecret+"\n"); err != nil {
				t.Fatal(err)
			}
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		output := readTerminal(t, master)
		if !strings.Contains(output, want) {
			output += readTerminal(t, master)
		}
		noDisclosure(t, output)
		if !strings.Contains(output, want) {
			t.Fatal("unexpected terminal result")
		}
	}
	interactive("Catalog configured", "auth", "setup", "--client-id", "demo", "--country", "US", "--redirect", redirect)
	read := func(args ...string) cli.Result {
		t.Helper()
		mu.Lock()
		before, me := refreshes, identities
		mu.Unlock()
		out, _ := f.run(t, 0, append(args, "--json")...)
		mu.Lock()
		renewed := refreshes == before+1 && identities == me+1
		mu.Unlock()
		if !renewed {
			t.Fatal("expected one refresh and identity check in", args)
		}
		noDisclosure(t, out)
		var result cli.Result
		if json.Unmarshal([]byte(out), &result) != nil || result.Status != "ok" {
			t.Fatal("invalid result")
		}
		return result
	}
	for i, grant := range []string{"playlists.read", "collection.read"} {
		interactive("Demo", "auth", "login", "--access", grant)
		status := read("auth", "status")
		if status.Kind != "session" || len(status.Data) != 1 {
			t.Fatal(status)
		}
		grants, ok := status.Data[0]["grants"].([]any)
		wantGrants := strings.Fields(scopes[i])
		if !ok || len(grants) != len(wantGrants) {
			t.Fatal(status)
		}
		for _, grant := range wantGrants {
			if !slices.Contains(grants, any(grant)) {
				t.Fatal("missing grant", grant)
			}
		}
		delete(status.Data[0], "grants")
		if !reflect.DeepEqual(status.Data[0], cli.Row{"signedIn": true, "accountId": "u1", "name": "Demo", "region": "MX"}) {
			t.Fatal(status)
		}
		show := read("show", "playlist:p7")
		if len(show.Data) != 1 || show.Data[0]["id"] != "p7" || show.Data[0]["name"] != "Gym" {
			t.Fatal(show)
		}
		entries := read("playlist", "entries", "p7", "--all", "--fields", "position,id,entryId")
		want := []cli.Row{{"position": 1.0, "id": "101", "entryId": "a"}, {"position": 2.0, "id": "102", "entryId": "b"}, {"position": 3.0, "id": "101", "entryId": "c"}}
		if entries.Kind != "entry" || entries.Page == nil || !entries.Page.Complete || entries.Page.Next != nil || !reflect.DeepEqual(entries.Data, want) {
			t.Fatal(entries)
		}
	}
	mu.Lock()
	invalid := logins != 2 || refreshes != 6 || identities != 8 || shows != 4 || restrictions != 4 || !slices.Equal(cursors, []string{"", "two", "", "two"})
	mu.Unlock()
	if invalid {
		t.Fatalf("login %d refresh %d identity %d metadata %d restricted %d pages %v", logins, refreshes, identities, shows, restrictions, cursors)
	}

	t.Run("catalog", func(t *testing.T) { catalogProbes(t, f.profile) })
	t.Run("discovery", func(t *testing.T) { t46Discovery(t, f.profile) })
	t.Run("personal", func(t *testing.T) { t46Personal(t, f, interactive) })
}

func t46Personal(t *testing.T, f catalogFixture, interactive func(string, ...string)) {
	t.Setenv("XDG_STATE_HOME", f.profile)
	owned := f.page(t, "playlist", "playlist", "list", "--scope", "owned", "--all")
	if len(owned.Data) != 2 || owned.Data[0]["id"] != "p7" || owned.Data[1]["id"] != "p8" {
		t.Fatal(owned)
	}
	// Only the owned directory establishes ownership when both responses omit owners.
	out, _ := f.run(t, 0, "show", "playlist:p8", "--fields", "id,ownerId", "--json")
	app := showResult(t, out, "playlist", 1)
	if owned.Data[1]["ownerId"] != "u1" || !reflect.DeepEqual(app.Data[0], cli.Row{"id": owned.Data[1]["id"], "ownerId": nil}) {
		t.Fatal("owner evidence must stay scoped to the directory")
	}
	f.run(t, 3, "mix", "list", "--json")
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(p.SaveRules(t.Context(), "u1", "Gym", []string{"--from", "favorites"}), p.Close()); err != nil {
		t.Fatal(err)
	}
	logout := func(id string) {
		t.Helper()
		reports, _ := f.run(t, 0, "proposal", "list", "--json")
		if !strings.Contains(reports, `"data":[]`) {
			t.Fatal("unexpected outstanding report")
		}
		out, _ := f.run(t, 0, "auth", "logout", "--json")
		if !strings.Contains(out, `"signedIn":false`) {
			t.Fatal(out)
		}
		if _, err := fakeRing(f.profile).Get(session.UserService("demo"), id); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("personal grant remains")
		}
		f.run(t, 3, "collection", "list", "track", "--json")
		if rows := f.page(t, "track", "search", "track", "Run"); len(rows.Data) != 2 {
			t.Fatal(rows)
		}
	}
	logout("u1")
	for _, id := range []string{"u2", "u1"} {
		interactive("Demo", "auth", "login", "--access", "collection.read")
		status, _ := f.run(t, 0, "auth", "status", "--json")
		if !strings.Contains(status, `"accountId":"`+id+`"`) {
			t.Fatal(status)
		}
		if id == "u2" {
			f.run(t, 4, "select", "--rules", "Gym", "--json")
			logout(id)
			continue
		}
		f.run(t, 3, "playlist", "list", "--scope", "owned", "--json")
		saved := f.page(t, "playlist", "playlist", "list", "--scope", "saved", "--all")
		if len(saved.Data) != 1 || saved.Data[0]["id"] != "p9" {
			t.Fatal(saved)
		}
		tracks := f.page(t, "track", "collection", "list", "track", "--all")
		if len(tracks.Data) != 1 || tracks.Data[0]["id"] != "101" {
			t.Fatal(tracks)
		}
		raw, _ := f.run(t, 0, "collection", "check", "track:101", "track:102", "--json")
		var result cli.Result
		if json.Unmarshal([]byte(raw), &result) != nil || len(result.Data) != 2 || result.Data[0]["saved"] != true || result.Data[1]["saved"] != false {
			t.Fatal(raw)
		}
		raw, _ = f.run(t, 0, "select", "--rules", "Gym", "--fields", "id", "--json")
		result = cli.Result{}
		if json.Unmarshal([]byte(raw), &result) != nil || !reflect.DeepEqual(result.Data, []cli.Row{{"id": "101"}}) {
			t.Fatal(raw)
		}
		logout(id)
	}
}

// C01-C04, C06 and C10-C13. The app registration is US. Each catalog
// request must use the active account's MX country with the app bearer.
func t46Discovery(t *testing.T, profile string) {
	f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/playlists/pub":
			io.WriteString(w, `{"data":{"type":"playlists","id":"pub","attributes":{"accessType":"PUBLIC"}}}`)
		case "/v2/playlists/pub/relationships/items":
			io.WriteString(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"a"}},{"type":"tracks","id":"102","meta":{"itemId":"b"}}]}`)
		case "/v2/artists/7/relationships/albums":
			io.WriteString(w, `{"data":[{"type":"albums","id":"31"}]}`)
		case "/v2/albums/31/relationships/items":
			io.WriteString(w, `{"data":[{"type":"tracks","id":"101"}]}`)
		case "/v2/artists/7/relationships/similarArtists":
			io.WriteString(w, `{"data":[{"type":"artists","id":"8"}]}`)
		case "/v2/albums/31/relationships/similarAlbums":
			io.WriteString(w, `{"data":[{"type":"albums","id":"32"}]}`)
		case "/v2/tracks/101/relationships/radio", "/v2/artists/7/relationships/radio":
			io.WriteString(w, `{"data":[{"type":"playlists","id":"r1"}]}`)
		case "/v2/playlists/r1/relationships/items":
			io.WriteString(w, `{"data":[{"type":"tracks","id":"104"}]}`)
		case "/v2/tracks/101/relationships/similarTracks":
			io.WriteString(w, `{"data":[{"type":"tracks","id":"104"},{"type":"tracks","id":"103"}]}`)
		case "/v2/tracks/102/relationships/similarTracks":
			switch r.URL.Query().Get("page[cursor]") {
			case "":
				io.WriteString(w, `{"data":[{"type":"tracks","id":"105"}],"links":{"next":"?page[cursor]=more"}}`)
			case "more":
				io.WriteString(w, `{"data":[{"type":"tracks","id":"104"}]}`)
			default:
				t.Error("wrong cursor")
				w.WriteHeader(400)
			}
		default:
			t.Error("unexpected catalog read", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	f.profile = profile
	track := []any{"track:101"}
	artist := []any{"artist:7"}
	for _, tc := range []struct {
		kind, args string
		rows       []cli.Row
	}{
		{"entry", "playlist entries https://tidal.com/playlist/pub --fields id,entryId", []cli.Row{{"id": "101", "entryId": "a"}, {"id": "102", "entryId": "b"}}},
		{"album", "artist releases 7 --fields id", []cli.Row{{"id": "31"}}},
		{"track", "album tracks 31 --fields id", []cli.Row{{"id": "101"}}},
		{"track", "radio track:101 --fields id,seeds,stationId", []cli.Row{{"id": "104", "seeds": track, "stationId": "r1"}}},
		{"track", "radio artist:7 --fields id,seeds,stationId", []cli.Row{{"id": "104", "seeds": artist, "stationId": "r1"}}},
		{"artist", "similar artist:7 --fields id,seeds", []cli.Row{{"id": "8", "seeds": artist}}},
		{"album", "similar album:31 --fields id,seeds", []cli.Row{{"id": "32", "seeds": []any{"album:31"}}}},
		{"track", "similar track:101 --fields id,seeds", []cli.Row{{"id": "104", "seeds": track}, {"id": "103", "seeds": track}}},
		{"track", "recommend playlist:pub --fields id,seeds", []cli.Row{{"id": "104", "seeds": []any{"track:101", "track:102"}}, {"id": "103", "seeds": track}, {"id": "105", "seeds": []any{"track:102"}}}},
	} {
		t.Run(tc.args, func(t *testing.T) {
			result := f.page(t, tc.kind, strings.Fields(tc.args+" --all")...)
			if result.Page.Next != nil || !reflect.DeepEqual(result.Data, tc.rows) {
				t.Fatal(result)
			}
		})
	}
}

// C07-C09. Only identity and recommendations.read are granted.
func TestT46MixSmoke(t *testing.T) {
	rt := mixFixture(t, false)
	f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
	list := f.page(t, "mix", "mix", "list", "--all")
	if len(list.Data) != 4 || list.Data[0]["id"] != "d1" {
		t.Fatal(list)
	}
	for i, id := range []string{"d2", "discover", "new"} {
		if list.Data[i+1]["id"] != id {
			t.Fatal(list)
		}
		result := f.page(t, "track", "mix", "tracks", id, "--fields", "id,mixId", "--all")
		if result.Page.Next != nil || !reflect.DeepEqual(result.Data, []cli.Row{{"id": "B", "mixId": id}, {"id": "A", "mixId": id}, {"id": "B", "mixId": id}}) {
			t.Fatal(result)
		}
	}
}
