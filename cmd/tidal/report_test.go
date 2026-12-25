package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

func reportCommand(t *testing.T, rt *runtime, exit int, cmd string) (string, string) {
	t.Helper()
	var out, diag bytes.Buffer
	got := run(t.Context(), rt, cli.Streams{Out: &out, Err: &diag}, strings.Fields(cmd+" --json"))
	if got != exit || exit != 0 && out.Len() > 0 || exit == 0 && diag.Len() > 0 {
		t.Fatal(cmd, got, out.String(), diag.String())
	}
	return out.String(), diag.String()
}

func reportPreview(t *testing.T, rt *runtime) string {
	t.Helper()
	out, _ := reportCommand(t, rt, 0, "playlist remove p7 --entry e73")
	var result cli.Result
	if json.Unmarshal([]byte(out), &result) != nil || result.Status != "preview" {
		t.Fatal(out)
	}
	return result.Data[0]["id"].(string)
}

func reportRuntime(t *testing.T) *runtime {
	return personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("write", r.Method)
		}
		switch r.URL.Path {
		case "/v2/playlists/p7":
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7","attributes":{"name":"Gym","accessType":"UNLISTED"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		case "/v2/playlists/p7/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101","meta":{"itemId":"e71"}},{"type":"tracks","id":"101","meta":{"itemId":"e73"}}]}`)
		case "/v2/searchResults":
			if r.Header.Get("Authorization") != "Bearer "+fakeAppToken || r.URL.Query().Get("countryCode") != "US" {
				t.Error("wrong catalog route")
			}
			fmt.Fprint(w, runTracks)
		default:
			t.Error(r.URL)
		}
	}, "playlists.read", "playlists.write")
}

func TestK04J04LogoutSmoke(t *testing.T) {
	rt := reportRuntime(t)
	id := reportPreview(t, rt)
	pending := reportPreview(t, rt)
	out, _ := reportCommand(t, rt, 0, "proposal list")
	if !strings.Contains(out, id) || !strings.Contains(out, "1970-01-01T00:46:40Z") {
		t.Fatal(out)
	}
	for _, bad := range []string{id[:63], "bad/id", "missing"} {
		if _, diag := reportCommand(t, rt, 4, "proposal reject "+bad); !strings.Contains(diag, "UNUSABLE_PROPOSAL") {
			t.Fatal(diag)
		}
	}
	out, _ = reportCommand(t, rt, 0, "proposal show "+id)
	if !strings.Contains(out, `"entryId":"e73"`) || !strings.Contains(out, `"status":"ok"`) || strings.Contains(out, "verified") {
		t.Fatal(out)
	}
	out, _ = reportCommand(t, rt, 0, "proposal reject "+id)
	if !strings.Contains(out, `"status":"rejected"`) {
		t.Fatal(out)
	}
	reportCommand(t, rt, 4, "proposal show "+id)
	out, _ = reportCommand(t, rt, 0, "auth logout")
	if out != `{"status":"ok","kind":"session","data":[{"accountId":null,"grants":[],"name":null,"region":null,"signedIn":false}]}`+"\n" {
		t.Fatal(out)
	}
	if _, err := rt.Secrets.Get(session.UserService("demo"), "u1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("grant remains")
	}
	reportCommand(t, rt, 4, "proposal reject "+pending)
	reportCommand(t, rt, 3, "playlist list")
	out, _ = reportCommand(t, rt, 0, "search track Run")
	if !strings.Contains(out, "101") {
		t.Fatal(out)
	}
}

type cannotDelete struct{ session.Keyring }

func (cannotDelete) Delete(string, string) error { return errors.New("synthetic failure") }

func TestK04Cleanup(t *testing.T) {
	rt := reportRuntime(t)
	id := reportPreview(t, rt)
	ring := rt.Secrets
	rt.Secrets = cannotDelete{ring}
	if _, diag := reportCommand(t, rt, 3, "auth logout"); !strings.Contains(diag, "tidal auth logout") {
		t.Fatal(diag)
	}
	out, _ := reportCommand(t, rt, 0, "auth status")
	if !strings.Contains(out, `"signedIn":false`) {
		t.Fatal(out)
	}
	p, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := account(rt, p).SignIn(t.Context(), nil); !errors.Is(err, session.ErrCleanup) {
		t.Fatal(err)
	}
	if _, err := p.Load(t.Context(), review.Scope{ClientID: "demo", AccountID: "u1"}, id); !errors.Is(err, review.ErrUnusable) {
		t.Fatal(err)
	}
	p.Close()
	rt.Secrets = ring
	reportCommand(t, rt, 0, "auth logout")
	reportCommand(t, rt, 0, "auth logout")
}

type onOutput func()

func (f onOutput) Write(data []byte) (int, error) { f(); return len(data), nil }

func TestJ15ShowBarrier(t *testing.T) {
	rt := reportRuntime(t)
	id := reportPreview(t, rt)
	seed := func(q string, args ...any) {
		t.Helper()
		db, err := sql.Open("sqlite", filepath.Join(rt.Profile, "tidal-cli", "state.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed(`UPDATE proposals SET state='in-flight',progress='{"Unverified":[1],"Differences":[{"field":"position","expected":2,"observed":null}]}' WHERE id=?`, id)
	rt.Now = func() time.Time { return time.Unix(6000, 0) }
	if err := rt.Secrets.Delete(session.UserService("demo"), "u1"); err != nil {
		t.Fatal(err)
	}
	if _, diag := reportCommand(t, rt, 4, "playlist remove p7 --entry e73"); !strings.Contains(diag, id) {
		t.Fatal(diag)
	}
	list, _ := reportCommand(t, rt, 0, "proposal list")
	if !strings.Contains(list, "unverified") {
		t.Fatal(list)
	}
	blocked := func() {
		t.Helper()
		_, diag := reportCommand(t, rt, 4, "auth logout")
		if !strings.Contains(diag, id) {
			t.Fatal(diag)
		}
	}
	blocked()
	args := []string{"proposal", "show", id, "--json"}
	var diag bytes.Buffer
	if run(t.Context(), rt, cli.Streams{Out: brokenPreview{t}, Err: &diag}, args) != 1 {
		t.Fatal(diag.String())
	}
	blocked()
	var lock *store.Profile
	for _, action := range []onOutput{
		func() { seed("UPDATE proposals SET revision=revision+1") },
		func() {
			var err error
			lock, err = store.Open(t.Context())
			if err != nil {
				t.Fatal(err)
			}
		},
		func() { seed("CREATE TRIGGER block BEFORE UPDATE ON proposals BEGIN SELECT RAISE(ABORT,'fail'); END") },
	} {
		if run(t.Context(), rt, cli.Streams{Out: action, Err: &diag}, args) != 1 {
			t.Fatal("unexpected successful inspection")
		}
		if lock != nil {
			lock.Close()
			lock = nil
		}
		blocked()
	}
	seed("DROP TRIGGER block")
	for range 2 {
		out, _ := reportCommand(t, rt, 0, "proposal show "+id)
		if !strings.Contains(out, `"unverified":[1]`) || !strings.Contains(out, `"expected":2`) || !strings.Contains(out, `"observed":null`) {
			t.Fatal(out)
		}
	}
	reportCommand(t, rt, 0, "auth logout")
}

func TestJ04FailedRejectionDelivery(t *testing.T) {
	rt := reportRuntime(t)
	id := reportPreview(t, rt)
	var diag bytes.Buffer
	if run(t.Context(), rt, cli.Streams{Out: brokenPreview{t}, Err: &diag}, []string{"proposal", "reject", id}) != 1 {
		t.Fatal(diag.String())
	}
	reportCommand(t, rt, 4, "proposal reject "+id)
	out, _ := reportCommand(t, rt, 0, "proposal show "+id)
	if !strings.Contains(out, `"state":"rejected"`) {
		t.Fatal(out)
	}
	reportCommand(t, rt, 4, "proposal show "+id)
}
