package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

type scriptedWrite struct {
	approvalReads
	sends  int
	owned  []music.ResourceKey
	send   func(int) review.Response
	target music.PlaylistID
}

func (w *scriptedWrite) Eligibility(_ context.Context, ref music.ResourceKey) (music.Track, error) {
	return music.Track{ID: music.TrackID(ref.ID), Region: "MX", Availability: music.Available}, nil
}
func (w *scriptedWrite) Owned(context.Context) ([]music.ResourceKey, error) { return w.owned, nil }
func (w *scriptedWrite) Prepare(id music.PlaylistID, _ []edit.Change) (review.Prepared, error) {
	w.target = id
	return w, nil
}
func (w *scriptedWrite) Request() review.Request {
	return review.Request{Method: "POST", Path: "/fixture", Key: fmt.Sprint(w.sends + 1)}
}
func (w *scriptedWrite) Send(_ context.Context, s review.AuthorizedStep) (review.Response, error) {
	if err := s.Consume(w.Request()); err != nil {
		return review.Response{}, err
	}
	w.sends++
	return w.send(w.sends), nil
}

func scriptedApproval(db *Profile, w *scriptedWrite, target edit.Target) review.Approval {
	a := acceptance(db)
	a.Live = func(context.Context) (review.Observation, error) {
		return review.Observation{AccountID: "u1", Country: "MX", Grants: review.RequiredGrants(target), Evidence: w, Writer: w}, nil
	}
	return a
}

func scriptedProposal(t *testing.T, db *Profile, d edit.Draft) string {
	t.Helper()
	ctx := t.Context()
	grants := review.RequiredGrants(d.Target)
	if err := db.SaveAppSettings(ctx, "demo", "MX", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSession(ctx, "u1", "MX", grants); err != nil {
		t.Fatal(err)
	}
	plan, err := edit.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(review.Payload{Version: 1, Nonce: "nonce", Expires: claimTime.Add(30 * time.Minute), Scope: claimScope, Country: "MX", Grants: grants, Command: "fixture", Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	id := review.Digest(raw)
	if err = db.InsertProposal(ctx, claimScope, id, raw); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestJ07BatchStop(t *testing.T) {
	for _, refused := range []bool{true, false} {
		t.Run(fmt.Sprint(refused), func(t *testing.T) {
			isolate(t)
			db := openProfile(t)
			d := edit.Draft{Target: edit.Collection}
			for _, id := range []string{"a", "b", "c"} {
				d.Operations = append(d.Operations, edit.Operation{Op: edit.OpSave, Ref: music.ResourceKey{Type: music.Tracks, ID: id}})
			}
			id := scriptedProposal(t, db, d)
			w := &scriptedWrite{}
			w.send = func(n int) review.Response {
				if n == 1 {
					w.refs = []music.ResourceKey{d.Operations[0].Ref}
					return review.Response{Status: 200}
				}
				if refused {
					return review.Response{Status: 429, Refused: true}
				}
				return review.Response{}
			}
			p, err := review.Approve(t.Context(), scriptedApproval(db, w, d.Target), id)
			g := p.Progress
			if err == nil || w.sends != 2 || !g.Valid(3) || !slices.Equal(g.Verified, []int{1}) || !slices.Equal(g.Pending, []int{3}) || refused != (p.State == "partial" && slices.Equal(g.Failed, []int{2})) || !refused != (p.State == "unverified" && slices.Equal(g.Unverified, []int{2})) {
				t.Fatal(err, p.State, g)
			}
			if db.CheckReports(t.Context(), claimScope) == nil {
				t.Fatal("missing inspection")
			}
		})
	}
}

func TestJ13J15DurableIdentity(t *testing.T) {
	for _, mode := range []string{"lost", "fault", "restart", "success"} {
		t.Run(mode, func(t *testing.T) {
			isolate(t)
			ctx := t.Context()
			name, desc, visibility := "Gym", "", "UNLISTED"
			key := music.ResourceKey{Type: music.Tracks, ID: "a"}
			add := edit.Operation{Op: edit.OpAdd, Ref: key, KeepDuplicates: true}
			d := edit.Draft{Target: edit.NewPlaylist, Operations: []edit.Operation{
				{Op: edit.OpCreate, Settings: edit.Settings{Name: &name, Description: &desc, Visibility: &visibility}}, add, add,
				{Op: edit.OpEdit, Settings: edit.Settings{Visibility: &visibility}},
			}, Final: []edit.Slot{{Addition: 2}, {Addition: 3}}}
			w := &scriptedWrite{}
			var id string
			t.Run("apply", func(t *testing.T) {
				db := openProfile(t)
				id = scriptedProposal(t, db, d)
				if mode == "fault" {
					if _, err := db.db.Exec("CREATE TRIGGER fail BEFORE UPDATE ON proposals WHEN OLD.state='in-flight' BEGIN SELECT RAISE(ABORT,'fault'); END"); err != nil {
						t.Fatal(err)
					}
				}
				w.send = func(n int) review.Response {
					if n == 1 {
						w.snapshot = music.Snapshot{ID: "new", OwnerID: "u1", Name: name, Description: &desc, Visibility: visibility, Link: "fixture"}
						if mode == "lost" {
							return review.Response{}
						}
						return review.Response{Status: 201, Creation: &review.Creation{ID: "new"}}
					}
					if w.target != "new" {
						t.Fatal("missing creation ID")
					}
					if n == 2 {
						w.snapshot.Revision = "r2"
						w.snapshot.Entries = []music.Occurrence{{Resource: key, ItemID: "x"}, {Resource: key, ItemID: "y"}}
						return review.Response{Status: 200, Added: []review.Added{{Ref: key, ItemID: "x"}, {Ref: key, ItemID: "y"}}}
					}
					return review.Response{Status: 200}
				}
				a := scriptedApproval(db, w, d.Target)
				observe := a.Live
				a.Live = func(ctx context.Context) (review.Observation, error) {
					r, err := db.Load(ctx, claimScope, id)
					if err != nil {
						t.Fatal(err)
					}
					if r.State == "in-flight" && mode != "lost" {
						if w.sends == 1 && r.Progress.Attempts[0].Creation.ID != "new" || w.sends == 2 && r.Progress.Attempts[1].Added[1].ItemID != "y" {
							t.Fatal("missing durable response")
						}
					}
					return observe(ctx)
				}
				if mode == "restart" {
					local := a.Local
					a.Local = func(s review.Scope) error {
						if w.sends == 2 {
							return context.Canceled
						}
						return local(s)
					}
				}
				p, err := review.Approve(ctx, a, id)
				if mode == "fault" {
					if _, e := db.db.Exec("DROP TRIGGER fail"); e != nil {
						t.Fatal(e)
					}
				}
				switch mode {
				case "lost", "fault":
					if !errors.Is(err, review.ErrUnverified) || p.Progress.Created != nil || w.sends != 1 || len(p.Progress.Pending) != 3 || p.Progress.Attempts[0].Creation != nil {
						t.Fatal(err, p.Progress)
					}
				case "success":
					if err != nil || p.State != "verified" || p.Progress.Created.Link != "fixture" || w.sends != 3 {
						t.Fatal(err, p)
					}
				case "restart":
					if p.State != "recoverable" || db.CheckReports(ctx, claimScope) == nil {
						t.Fatal(err, p)
					}
				}
			})
			if mode == "lost" || mode == "fault" {
				db := openProfile(t)
				now := claimTime.Add(time.Hour)
				rows, err := review.List(ctx, db, claimScope, now)
				if err != nil || len(rows) != 1 || rows[0].State != "unverified" {
					t.Fatal(err, rows)
				}
				p, err := review.Inspect(ctx, db, claimScope, id, now)
				if err != nil || !p.MissingCreationID() || db.Delivered(ctx, p, true) != nil {
					t.Fatal(err, p)
				}
				a := scriptedApproval(db, w, d.Target)
				a.Now = func() time.Time { return now }
				a.Live = func(context.Context) (review.Observation, error) {
					t.Fatal("looked up playlist without creation ID")
					return review.Observation{}, nil
				}
				got, err := review.Retry(ctx, a, id)
				if !errors.Is(err, review.ErrUnverified) || got.State != "unverified" || len(got.Progress.Pending) != 3 || got.Progress.Created != nil || w.sends != 1 {
					t.Fatal(err, got)
				}
				return
			}
			if mode != "restart" {
				return
			}
			db := openProfile(t)
			p, err := review.Inspect(ctx, db, claimScope, id, claimTime)
			if err != nil || p.Progress.Bindings[3] != "y" || p.Progress.VerifiedRevision != "r2" {
				t.Fatal(err, p.Progress)
			}
			if err = db.Delivered(ctx, p, true); err != nil {
				t.Fatal(err)
			}
			w.snapshot.Entries[1].ItemID = "z"
			p, err = review.Retry(ctx, scriptedApproval(db, w, d.Target), id)
			if !errors.Is(err, review.ErrStale) || p.State != "stale" || w.sends != 2 || len(p.Progress.Differences) != 1 {
				t.Fatal(err, p)
			}
			diff := p.Progress.Differences[0]
			if diff.Expected != music.ItemID("y") || diff.Observed != music.ItemID("z") {
				t.Fatal(diff)
			}
		})
	}
}
