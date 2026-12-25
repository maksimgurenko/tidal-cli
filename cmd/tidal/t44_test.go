package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

// Every personal fixture checks the committed evidence at the HTTP boundary.
// A separate connection must see the attempt before the server acts on it.
type wireLedger struct {
	profile string
	seen    sync.Map
}

func (l *wireLedger) check(r *http.Request) error {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(l.profile, "tidal-cli", "state.db")+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var id string
	var raw, progress []byte
	var scope review.Scope
	if err := db.QueryRow("SELECT id,client_id,account_id,payload,progress FROM proposals WHERE state='in-flight'").Scan(&id, &scope.ClientID, &scope.AccountID, &raw, &progress); err != nil {
		return err
	}
	p, err := review.Decode(scope, id, raw)
	if err != nil {
		return err
	}
	var g review.Progress
	if json.Unmarshal(progress, &g) != nil || !g.Valid(len(p.Plan.Changes)) || len(g.Attempts) == 0 || len(g.Attempts) > len(p.Plan.Requests) {
		return fmt.Errorf("invalid progress for %s", id)
	}
	i := len(g.Attempts) - 1
	a := g.Attempts[i]
	batch := p.Plan.Requests[i]
	var numbers []int
	for n := batch.First; n <= batch.Last; n++ {
		numbers = append(numbers, n)
	}
	if a.Status != 0 || a.Unsent || a.Key == "" || a.At.Before(g.ApprovedAt) || !a.At.Before(g.ApprovedAt.Add(time.Hour)) || !slices.Equal(a.Changes, numbers) || !slices.Equal(g.Unverified, numbers) || len(g.Verified) != batch.First-1 {
		return fmt.Errorf("invalid attempt %s/%d", id, i)
	}
	target := p.Plan.Before.ID
	if g.Created != nil {
		target = music.PlaylistID(g.Created.ID)
	}
	// Encode the frozen batch independently of the dispatcher's chosen slice.
	expected, err := tidal.NewWriter("", func(*http.Request, string) error { return review.ErrUnusable }).Prepare(target, p.Plan.Changes[batch.First-1:batch.Last])
	if err != nil {
		return err
	}
	want := expected.Request()
	want.Key = a.Key
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	got := review.Request{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery, Body: string(b), Key: r.Header.Get("Idempotency-Key")}
	if want != a.Request || got != want {
		return fmt.Errorf("wire, journal and proposal disagree for %s/%d", id, i)
	}
	for _, key := range []string{a.Key, fmt.Sprintf("%s/%d", id, i)} {
		if _, seen := l.seen.LoadOrStore(key, true); seen {
			return fmt.Errorf("duplicate dispatch %s/%d", id, i)
		}
	}
	return nil
}

// Only the fixture child can replace a store with this decorator. Calls still
// hit the real SQLite transactions. Exit without running any deferred cleanup.
type crashStore struct {
	review.ApprovalStore
	point  string
	cancel context.CancelFunc
}

func (s crashStore) around(name string, commit func() error) error {
	if s.point == "before-"+name {
		os.Exit(91)
	}
	if err := commit(); err != nil {
		return err
	}
	if s.point == "after-"+name {
		os.Exit(91)
	}
	if name == "journal" && s.point == "cancel" {
		s.cancel()
	}
	return nil
}

func (s crashStore) Claim(ctx context.Context, p review.Proposal, now time.Time) error {
	name := "claim"
	if p.State == "recoverable" {
		name = "resume"
	}
	return s.around(name, func() error { return s.ApprovalStore.Claim(ctx, p, now) })
}

func (s crashStore) RecordStep(ctx context.Context, p review.Proposal, state string) error {
	name := "journal"
	if p.State == "in-flight" {
		name = "response"
	}
	return s.around(name, func() error { return s.ApprovalStore.RecordStep(ctx, p, state) })
}

func (s crashStore) Checkpoint(ctx context.Context, p review.Proposal, state string) error {
	return s.around(state, func() error { return s.ApprovalStore.Checkpoint(ctx, p, state) })
}

func configureWriteFixture(rt *runtime, option string) {
	switch {
	case option == "":
	case strings.HasPrefix(option, "disable="):
		delete(rt.Gates.Enabled, strings.TrimPrefix(option, "disable="))
	case option == "lower-requests":
		rt.Gates.MaxRequests = 1
	case option == "lower-entries":
		rt.Gates.MaxEntries = 1
	case option == "shuffle":
		registered["playlist shuffle"] = reorderPreview(func(n int, swap func(int, int)) { swap(0, n-1) })
	default:
		registered["proposal approve"] = func(ctx context.Context, rt *runtime, in cli.Input) error {
			return applyProposal(ctx, rt, in, in.Args[0], func(ctx context.Context, a review.Approval, id string) (review.Proposal, error) {
				ctx, cancel := context.WithCancel(ctx)
				defer cancel()
				if option == "pause-page" {
					pauseApproval(&a)
				}
				a.Store = crashStore{a.Store, option, cancel}
				if option == "deadline" {
					now := rt.Now()
					a.Now = func() time.Time {
						b, err := os.ReadFile(filepath.Join(rt.Profile, "clock"))
						if os.IsNotExist(err) {
							return now
						}
						d, err := time.ParseDuration(string(b))
						if err != nil {
							panic(err)
						}
						return now.Add(d)
					}
				}
				return review.Approve(ctx, a, id)
			})
		}
	}
}

func writeChild(t *testing.T, f catalogFixture, option string, code int, command string) (string, string) {
	t.Helper()
	cmd := fixtureCommand(t, f.profile, f.server, f.now, strings.Fields(command)...)
	cmd.Env = append(cmd.Env, "FIXTURE_WRITE="+option)
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	err := cmd.Run()
	wantError := code != 0 && code != 91
	wantResult := code == 0 || code == 7 || code == 8
	badStreams := (diag.Len() != 0) != wantError || (out.Len() != 0) != wantResult || wantError && !strings.Contains(diag.String(), "error[")
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || badStreams {
		t.Fatalf("%s (%s) want %d, got %v: %s %s", command, option, code, err, out.String(), diag.String())
	}
	noDisclosure(t, out.String()+diag.String())
	return out.String(), diag.String()
}

func TestT44SecondCopySmoke(t *testing.T) {
	after := []removalItem{secondCopy[0], secondCopy[1], secondCopy[3]}
	for _, scenario := range []string{"position", "entry", "swap", "readback swap", "wrong survivor", "lost", "failed stale"} {
		t.Run(scenario, func(t *testing.T) {
			s := &removalServer{items: secondCopy, after: after, lost: scenario == "lost", swapAfter: scenario == "readback swap"}
			if scenario == "wrong survivor" {
				s.after = []removalItem{secondCopy[2], secondCopy[1], secondCopy[3]}
			}
			f := s.fixture(t)
			for _, by := range []string{"id", "isrc"} {
				out, _ := f.run(t, 0, "analyze", "duplicates", "p7", "--by", by, "--json")
				if !strings.Contains(out, `"entryId":"a1"`) || !strings.Contains(out, `"entryId":"a2"`) || strings.Contains(out, `"entryId":"c1"`) != (by == "isrc") || strings.Contains(out, `"entryId":"b1"`) {
					t.Fatal(out)
				}
			}
			selector, value := "--positions", "3"
			if scenario == "entry" {
				selector, value = "--entry", "a2"
			}
			id := previewRemoval(t, f, selector, value, secondCopy, after, secondCopy[2:3])
			s.check(t, false)
			s.set(secondCopy, removeA)
			switch scenario {
			case "swap", "failed stale":
				code := 5
				if scenario == "failed stale" {
					db, err := sql.Open("sqlite", filepath.Join(f.profile, "tidal-cli", "state.db"))
					if err != nil {
						t.Fatal(err)
					}
					_, err = db.Exec("CREATE TRIGGER fail_stale BEFORE UPDATE ON proposals WHEN new.state='stale' BEGIN SELECT RAISE(ABORT,'stale failure'); END")
					if err != nil {
						t.Fatal(err)
					}
					db.Close()
					code = 1
				}
				s.Lock()
				s.swapPageOne = true
				s.Unlock()
				f.run(t, code, "proposal", "approve", id)
				s.check(t, false)
				s.set(secondCopy, "")
				if scenario == "failed stale" {
					shown, _ := f.run(t, 0, "proposal", "show", id, "--json")
					if !strings.Contains(shown, `"state":"stopped"`) {
						t.Fatal(shown)
					}
				}
			case "readback swap", "wrong survivor", "lost":
				out, _ := writeChild(t, f, "", 8, "proposal approve "+id+" --json")
				if !strings.Contains(out, `"unverified":[1]`) {
					t.Fatal(out)
				}
				s.check(t, true)
			default:
				out, _ := f.run(t, 0, "proposal", "approve", id, "--json")
				if !strings.Contains(out, `"verified":[1]`) {
					t.Fatal(out)
				}
				s.check(t, true)
				rows := f.page(t, "entry", "playlist", "entries", "p7", "--all")
				if len(rows.Data) != len(after) {
					t.Fatal(rows)
				}
				for i, item := range after {
					if rows.Data[i]["entryId"] != item.entry || rows.Data[i]["id"] != item.track {
						t.Fatal(rows)
					}
				}
			}
			f.run(t, 4, "proposal", "approve", id)
			f.run(t, 4, "proposal", "retry", id)
		})
	}
}

func TestT44Deadline(t *testing.T) {
	for _, scenario := range []string{"expired", "unverified", "verified"} {
		t.Run(scenario, func(t *testing.T) {
			var armed atomic.Bool
			var sends atomic.Int32
			var clock string
			tick := func(d time.Duration) {
				if err := os.WriteFile(clock, []byte(d.String()), 0600); err != nil {
					t.Error(err)
				}
			}
			rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v2/tracks/"):
					fmt.Fprintf(w, `{"data":%s,"included":[%s]}`, refreshTrack(strings.TrimPrefix(r.URL.Path, "/v2/tracks/")), refreshRule)
				case r.URL.Path != "/v2/userCollectionTracks/me/relationships/items":
					t.Error(r.URL)
					w.WriteHeader(404)
				case r.Method == "GET":
					if armed.Swap(false) {
						tick(time.Hour - time.Nanosecond)
					}
					if sends.Load() == 0 {
						fmt.Fprint(w, `{"data":[]}`)
						return
					}
					if scenario == "unverified" {
						w.WriteHeader(503)
						return
					}
					fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101"}]}`)
				case r.Method == "POST":
					if sends.Add(1) != 1 {
						t.Error("extra dispatch")
					}
					tick(time.Hour) // The response is still held by the server.
					if scenario == "unverified" {
						panic(http.ErrAbortHandler)
					}
					fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101"}]}`)
				default:
					t.Error(r.Method)
				}
			}, "collection.read", "collection.write")
			f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
			clock = filepath.Join(rt.Profile, "clock")
			refs := []string{"track:101", "track:102"}
			code := 7
			if scenario == "verified" {
				refs = refs[:1]
				code = 0
			}
			if scenario == "unverified" {
				code = 8
			}
			id := favoritePreview(t, f, "save", refs...)
			armed.Store(true)
			out, _ := writeChild(t, f, "deadline", code, "proposal approve "+id+" --json")
			deadline := f.now.Add(time.Hour)
			if !strings.Contains(out, `"state":"`+scenario+`"`) || !strings.Contains(out, deadline.UTC().Format(time.RFC3339Nano)) {
				t.Fatal(out)
			}
			f.now = deadline
			if code != 0 {
				p := readProposal(t, id, scenario, true)
				g := p.Progress
				if !p.Deadline.Equal(deadline) || len(g.Attempts) != 1 || !g.Attempts[0].At.Equal(deadline.Add(-time.Nanosecond)) || !slices.Equal(g.Pending, []int{2}) || code == 7 && !slices.Equal(g.Verified, []int{1}) || code == 8 && !slices.Equal(g.Unverified, []int{1}) {
					t.Fatal(g)
				}
				f.run(t, 4, "proposal", "retry", id)
				shown, _ := f.run(t, 0, "proposal", "show", id, "--json")
				if !strings.Contains(shown, `"state":"`+scenario+`"`) || !strings.Contains(shown, `"pending":[2]`) {
					t.Fatal(shown)
				}
			}
			if code == 8 {
				writeChild(t, f, "", 8, "proposal retry "+id+" --json")
			} else {
				f.run(t, 4, "proposal", "retry", id)
			}
			if sends.Load() != 1 {
				t.Fatal(sends.Load())
			}
		})
	}
}

func readProposal(t *testing.T, id, state string, barrier bool) review.Proposal {
	t.Helper()
	db, err := store.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scope, err := db.ActiveScope(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p, err := db.Load(t.Context(), scope, id)
	if err != nil || p.State != state {
		t.Fatal(p.State, err)
	}
	err = db.CheckReports(t.Context(), scope)
	var required *review.InspectionRequired
	if barrier && (!errors.As(err, &required) || required.ID != id) || !barrier && err != nil {
		t.Fatal("inspection", err)
	}
	return p
}

func TestT44Crash(t *testing.T) {
	for _, tc := range []struct {
		point, state           string
		sent, attempts, status int
		barrier                bool
	}{
		{"before-claim", "pending", 0, 0, 0, false},
		{"after-claim", "stopped", 0, 0, 0, false},
		{"before-journal", "stopped", 0, 0, 0, false},
		{"after-journal", "unverified", 0, 1, 0, true},
		{"before-response", "unverified", 1, 1, 0, true},
		{"after-response", "unverified", 1, 1, 200, true},
		{"before-recoverable", "unverified", 1, 1, 200, true},
		{"after-recoverable", "recoverable", 1, 1, 200, true},
		{"before-resume", "recoverable", 1, 1, 200, true},
		{"after-resume", "stopped", 1, 1, 200, true},
		{"before-verified", "unverified", 2, 2, 200, true},
		{"after-verified", "verified", 2, 2, 200, false},
	} {
		t.Run(tc.point, func(t *testing.T) {
			s := new(favoriteServer)
			f := s.fixture(t)
			id := favoritePreview(t, f, "save", "track:101", "track:102")
			f.run(t, 0, "proposal", "show", id)
			writeChild(t, f, tc.point, 91, "proposal approve "+id+" --json")
			ledger := []string{"POST tracks:101", "POST tracks:102"}
			s.expect(t, ledger[:tc.sent]...)
			list, _ := f.run(t, 0, "proposal", "list", "--json")
			if !strings.Contains(list, id) || !strings.Contains(list, `"state":"`+tc.state+`"`) {
				t.Fatal(list)
			}
			p := readProposal(t, id, tc.state, tc.barrier)
			if tc.state == "pending" {
				if p.Progress != nil || !p.Deadline.Equal(f.now.Add(30*time.Minute)) {
					t.Fatal(p)
				}
				f.run(t, 0, "proposal", "reject", id)
				return
			}
			g := p.Progress
			if !p.Deadline.Equal(f.now.Add(time.Hour)) || !g.Valid(2) || len(g.Attempts) != tc.attempts || tc.attempts > 0 && g.Attempts[tc.attempts-1].Status != tc.status {
				t.Fatal(g)
			}
			if tc.barrier {
				for _, cmd := range []string{"proposal retry " + id, "proposal approve " + id, "collection save track:103", "auth logout"} {
					_, diag := f.run(t, 4, strings.Fields(cmd)...)
					if !strings.Contains(diag, "INSPECTION_REQUIRED") || !strings.Contains(diag, id) {
						t.Fatal(cmd, diag)
					}
				}
			}
			shown, _ := f.run(t, 0, "proposal", "show", id, "--json")
			if !strings.Contains(shown, `"state":"`+tc.state+`"`) {
				t.Fatal(shown)
			}
			f.run(t, 4, "proposal", "approve", id)
			sends := tc.sent
			switch tc.state {
			case "recoverable":
				out, _ := f.run(t, 0, "proposal", "retry", id, "--json")
				if !strings.Contains(out, `"verified":[1,2]`) {
					t.Fatal(out)
				}
				sends++
			case "unverified":
				code := []int{8, 7, 0}[tc.sent]
				out, _ := writeChild(t, f, "", code, "proposal retry "+id+" --json")
				if !strings.Contains(out, []string{`"unverified":[1]`, `"verified":[1]`, `"verified":[1,2]`}[tc.sent]) {
					t.Fatal(out)
				}
			default:
				f.run(t, 4, "proposal", "retry", id)
			}
			s.expect(t, ledger[:sends]...)
		})
	}
}

func TestT44Policy(t *testing.T) {
	for _, option := range []string{"disable=playlist add", "disable=playlist entries", "disable=show", "lower-entries"} {
		t.Run(option, func(t *testing.T) {
			f := newInsertFixture(t)
			id := f.preview(t, "add", "p7", "101", "102")
			code := 1
			if option == "lower-entries" {
				code = 4
			}
			for _, cmd := range []string{"playlist add p7 101 102", "proposal approve " + id} {
				_, diag := writeChild(t, f.catalogFixture, option, code, cmd)
				if code == 1 && !strings.Contains(diag, strings.TrimPrefix(option, "disable=")) {
					t.Fatal(diag)
				}
			}
			readProposal(t, id, "pending", false)
			f.mu.Lock()
			f.lost = true
			f.mu.Unlock()
			writeChild(t, f.catalogFixture, "", 8, "proposal approve "+id+" --json")
			f.mu.Lock()
			f.offline = false
			f.mu.Unlock()
			writeChild(t, f.catalogFixture, option, 0, "proposal show "+id)
			if option == "disable=playlist entries" {
				writeChild(t, f.catalogFixture, option, 8, "proposal retry "+id+" --json")
				readProposal(t, id, "unverified", false)
			} else {
				out, _ := writeChild(t, f.catalogFixture, option, 0, "proposal retry "+id+" --json")
				if !strings.Contains(out, `"verified":[1,2]`) {
					t.Fatal(out)
				}
			}
			if f.writeCount() != 1 {
				t.Fatal("replay")
			}
		})
	}
	for _, option := range []string{"disable=collection save", "disable=collection list", "disable=collection check", "lower-requests"} {
		t.Run(option, func(t *testing.T) {
			s := new(favoriteServer)
			f := s.fixture(t)
			id := favoritePreview(t, f, "save", "track:101", "track:102")
			code := 1
			if option == "lower-requests" {
				code = 4
			}
			writeChild(t, f, option, code, "collection save track:101 track:102")
			writeChild(t, f, option, code, "proposal approve "+id)
			readProposal(t, id, "pending", false)
			writeChild(t, f, "before-response", 91, "proposal approve "+id)
			writeChild(t, f, option, 0, "proposal show "+id)
			if option == "disable=collection list" || option == "disable=collection check" {
				writeChild(t, f, option, 8, "proposal retry "+id+" --json")
			} else {
				out, _ := writeChild(t, f, option, 7, "proposal retry "+id+" --json")
				if !strings.Contains(out, `"verified":[1]`) || !strings.Contains(out, `"pending":[2]`) {
					t.Fatal(out)
				}
			}
			s.expect(t, "POST tracks:101")
		})
	}
}

func TestT44BoundCopies(t *testing.T) {
	f := newInsertFixture(t)
	args := strings.Fields("add p7 --duplicates keep" + strings.Repeat(" 101", 51))
	id := f.preview(t, args...)
	writeChild(t, f.catalogFixture, "after-recoverable", 91, "proposal approve "+id)
	p := readProposal(t, id, "recoverable", true)
	if p.Progress.Bindings[2] != "e2" || len(p.Progress.Bindings) != 50 {
		t.Fatal(p.Progress)
	}
	f.run(t, 0, "proposal", "show", id)
	writeChild(t, f.catalogFixture, "lower-requests", 7, "proposal retry "+id+" --json")
	f.mu.Lock()
	f.entries[1] = strings.Replace(f.entries[1], "e2", "z", 1)
	f.mu.Unlock()
	out, _ := writeChild(t, f.catalogFixture, "", 7, "proposal retry "+id+" --json")
	for _, want := range []string{`"state":"stale"`, `"pending":[51]`, `"expected":"e2"`, `"observed":"z"`} {
		if !strings.Contains(out, want) {
			t.Fatal(out)
		}
	}
	if f.writeCount() != 1 {
		t.Fatal("sent second batch")
	}
}

func TestT44Omissions(t *testing.T) {
	for _, second := range []string{"101", "102"} {
		t.Run(second, func(t *testing.T) {
			f := newInsertFixture(t)
			id := f.preview(t, "add", "p7", "101", second, "--duplicates", "keep")
			f.mu.Lock()
			f.omitLast = true
			f.mu.Unlock()
			code := 7
			if second == "101" {
				code = 8
			}
			out, _ := writeChild(t, f.catalogFixture, "", code, "proposal approve "+id+" --json")
			f.run(t, 4, "proposal", "retry", id)
			f.run(t, 0, "proposal", "show", id)
			if code == 7 {
				if !strings.Contains(out, `"verified":[1]`) || !strings.Contains(out, `"failed":[2]`) {
					t.Fatal(out)
				}
				f.run(t, 4, "proposal", "retry", id)
			} else {
				retry, _ := writeChild(t, f.catalogFixture, "", 8, "proposal retry "+id+" --json")
				if !strings.Contains(out, `"unverified":[1,2]`) || retry != out {
					t.Fatal(out, retry)
				}
			}
			if f.writeCount() != 1 {
				t.Fatal("replayed omission")
			}
		})
	}
}

func TestT44ExpiredCreation(t *testing.T) {
	f := newInsertFixture(t)
	id := f.preview(t, "create", "Gym", "101")
	writeChild(t, f.catalogFixture, "before-response", 91, "proposal approve "+id)
	f.now = f.now.Add(2 * time.Hour)
	list, _ := f.run(t, 0, "proposal", "list", "--json")
	if !strings.Contains(list, id) || !strings.Contains(list, `"state":"unverified"`) {
		t.Fatal(list)
	}
	p := readProposal(t, id, "unverified", true)
	if !p.MissingCreationID() {
		t.Fatal(p.Progress)
	}
	f.run(t, 4, "proposal", "retry", id)
	shown, _ := f.run(t, 0, "proposal", "show", id, "--json")
	out, diag := writeChild(t, f.catalogFixture, "", 8, "proposal retry "+id+" --json")
	for _, doc := range []string{shown, out} {
		if !strings.Contains(doc, `"pending":[2]`) || !strings.Contains(doc, `"unverified":[1]`) {
			t.Fatal(doc)
		}
	}
	if !strings.Contains(diag, "--scope owned") || f.writeCount() != 1 {
		t.Fatal(diag)
	}
}
