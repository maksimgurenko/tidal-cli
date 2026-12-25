package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tidal-cli/internal/cli"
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
	scopes := []string{"user.read playlists.read", "user.read playlists.read collection.read"}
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
		if r.URL.Path == "/v2/playlists/p7" && bearer == "Bearer "+fakeAppToken && q.Get("countryCode") == "MX" {
			restrictions++
			w.WriteHeader(403)
			io.WriteString(w, `{"errors":[{"status":"403","code":"PLAYLIST_RESTRICTED"}]}`)
			return
		}
		if bearer != "Bearer "+fixtureUserToken {
			t.Error("missing personal credentials")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/v2/users/me" {
			identities++
			io.WriteString(w, `{"data":{"type":"users","id":"u1","attributes":{"country":"MX","username":"Demo"}}}`)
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
		var grants []any
		for _, s := range strings.Fields(scopes[i]) {
			grants = append(grants, s)
		}
		if status.Kind != "session" || !reflect.DeepEqual(status.Data, []cli.Row{{"signedIn": true, "accountId": "u1", "name": "Demo", "region": "MX", "grants": grants}}) {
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
	defer mu.Unlock()
	if logins != 2 || refreshes != 6 || identities != 8 || shows != 4 || restrictions != 4 || !slices.Equal(cursors, []string{"", "two", "", "two"}) {
		t.Fatalf("login %d refresh %d identity %d metadata %d restricted %d pages %v", logins, refreshes, identities, shows, restrictions, cursors)
	}
}
