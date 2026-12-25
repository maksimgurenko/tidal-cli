package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

var claimTime = time.Unix(3600, 0).UTC()
var claimScope = review.Scope{ClientID: "demo", AccountID: "u1"}

type approvalReads struct {
	review.Evidence
	refs     []music.ResourceKey
	snapshot music.Snapshot
}

func (e approvalReads) Playlist(context.Context, music.PlaylistID) (music.Snapshot, error) {
	return e.snapshot, nil
}
func (e approvalReads) Favorites(context.Context, string) ([]music.ResourceKey, error) {
	return e.refs, nil
}
func (e approvalReads) Eligibility(context.Context, music.ResourceKey) (music.Track, error) {
	panic("unexpected")
}

func seedClaim(t *testing.T, p *Profile) string {
	t.Helper()
	ctx := t.Context()
	grants := review.RequiredGrants(edit.Collection)
	if err := p.SaveAppSettings(ctx, "demo", "MX", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveSession(ctx, "u1", "MX", grants); err != nil {
		t.Fatal(err)
	}
	plan, err := edit.Compile(edit.Draft{Target: edit.Collection, Operations: []edit.Operation{
		{Op: edit.OpSave, Ref: music.ResourceKey{Type: music.Tracks, ID: "a"}},
		{Op: edit.OpSave, Ref: music.ResourceKey{Type: music.Tracks, ID: "b"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(review.Payload{Version: 1, Nonce: "nonce", Expires: claimTime.Add(30 * time.Minute), Scope: claimScope, Country: "MX", Grants: grants, Command: "collection save", Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	id := review.Digest(raw)
	if err := p.InsertProposal(ctx, claimScope, id, raw); err != nil {
		t.Fatal(err)
	}
	return id
}

func acceptance(p *Profile) review.Approval {
	return review.Approval{Store: p, Policy: review.Policy{Require: func(...string) error { return nil }, MaxEntries: 100, MaxRequests: 25}, Now: func() time.Time { return claimTime }, Local: func(review.Scope) error { return nil },
		Live: func(context.Context) (review.Observation, error) {
			return review.Observation{AccountID: "u1", Country: "MX", Grants: review.RequiredGrants(edit.Collection), Evidence: approvalReads{}}, nil
		}}
}

func TestJ11LostDecision(t *testing.T) {
	for _, state := range []string{"checking", "stale"} {
		t.Run(state, func(t *testing.T) {
			isolate(t)
			ctx := t.Context()
			var id string
			t.Run("crash", func(t *testing.T) {
				p := openProfile(t)
				id = seedClaim(t, p)
				if _, err := p.db.Exec(fmt.Sprintf(`CREATE TRIGGER fail BEFORE UPDATE OF state ON proposals WHEN NEW.state='%s' BEGIN SELECT RAISE(ABORT,'fault'); END`, state)); err != nil {
					t.Fatal(err)
				}
				a := acceptance(p)
				a.Live = func(ctx context.Context) (review.Observation, error) {
					r, err := p.Load(ctx, claimScope, id)
					if state == "checking" || err != nil || r.State != "checking" || r.Revision != 2 || len(r.Progress.Pending) != 2 || !r.Deadline.Equal(claimTime.Add(time.Hour)) {
						t.Fatal(r, err)
					}
					x, _ := acceptance(p).Live(ctx)
					x.Evidence = approvalReads{refs: []music.ResourceKey{r.Plan.Changes[0].Ref}}
					return x, nil
				}
				r, err := review.Approve(ctx, a, id)
				if err == nil || errors.Is(err, review.ErrStale) || state == "stale" && len(r.Progress.Differences) != 1 {
					t.Fatal(err, r)
				}
			})
			p := openProfile(t)
			r, err := p.Load(ctx, claimScope, id)
			if err != nil {
				t.Fatal(err)
			}
			if state == "checking" {
				if r.State != "pending" || r.Revision != 1 {
					t.Fatal(r)
				}
				return
			}
			if r.State != "stopped" {
				t.Fatal(r)
			}
			a := acceptance(p)
			if _, err := review.Approve(ctx, a, id); !errors.Is(err, review.ErrUnusable) {
				t.Fatal(err)
			}
			if _, err := review.Retry(ctx, a, id); !errors.Is(err, review.ErrUnusable) {
				t.Fatal(err)
			}
		})
	}
}

func TestJ18Checkpoint(t *testing.T) {
	isolate(t)
	p := openProfile(t)
	ctx := t.Context()
	id := seedClaim(t, p)
	a := acceptance(p)
	r, err := review.Approve(ctx, a, id)
	if err != nil || r.State != "checking" {
		t.Fatal(err, r)
	}
	r.Progress.Verified = []int{1}
	r.Progress.Pending = []int{2}
	if err := p.transition(ctx, r, r.Deadline, "recoverable"); err != nil {
		t.Fatal(err)
	}
	var inspect *review.InspectionRequired
	if _, err := review.Retry(ctx, a, id); !errors.As(err, &inspect) {
		t.Fatal(err)
	}
	checkpoint, err := review.Inspect(ctx, p, claimScope, id, claimTime)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Delivered(ctx, checkpoint, true); err != nil {
		t.Fatal(err)
	}
	a.Now = func() time.Time { return claimTime.Add(time.Minute) }
	resumed, err := review.Retry(ctx, a, id)
	if !errors.Is(err, review.ErrStale) || resumed.State != "stale" || resumed.Revision != 6 || !resumed.Deadline.Equal(r.Deadline) || len(resumed.Progress.Verified) != 1 || len(resumed.Progress.Differences) != 1 {
		t.Fatal(err, resumed)
	}
	if err := p.CheckReports(ctx, claimScope); !errors.As(err, &inspect) {
		t.Fatal(err)
	}
}

func TestJ03Race(t *testing.T) {
	if id := os.Getenv("TEST_CLAIM_ID"); id != "" {
		p, err := Open(t.Context())
		if errors.Is(err, ErrBusy) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		_, err = review.Approve(t.Context(), acceptance(p), id)
		if err == nil {
			fmt.Println("claimed")
		} else if !errors.Is(err, review.ErrUnusable) {
			t.Fatal(err)
		}
		return
	}
	isolate(t)
	var id string
	t.Run("seed", func(t *testing.T) { id = seedClaim(t, openProfile(t)) })
	var out [2]bytes.Buffer
	var procs []*exec.Cmd
	for i := range out {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestJ03Race$")
		cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "XDG_STATE_HOME=" + os.Getenv("XDG_STATE_HOME"), "TEST_CLAIM_ID=" + id}
		cmd.Stdout = &out[i]
		cmd.Stderr = &out[i]
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		procs = append(procs, cmd)
	}
	winners := 0
	for i, cmd := range procs {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err, out[i].String())
		}
		winners += bytes.Count(out[i].Bytes(), []byte("claimed"))
	}
	if winners != 1 {
		t.Fatal(winners)
	}
}

func TestJ11StaleOrderAfterCheckpoint(t *testing.T) {
	isolate(t)
	ctx := t.Context()
	var id string
	key := music.ResourceKey{Type: music.Tracks, ID: "a"}
	s := music.Snapshot{ID: "p", OwnerID: "u1", Name: "Gym", Visibility: "PUBLIC", Entries: []music.Occurrence{
		{PlaylistID: "p", Position: 1, ItemID: "x", Resource: key},
		{PlaylistID: "p", Position: 2, ItemID: "y", Resource: key},
	}}
	live := func(context.Context) (review.Observation, error) {
		return review.Observation{AccountID: "u1", Country: "MX", Grants: review.RequiredGrants(edit.Playlist), Evidence: approvalReads{snapshot: s}}, nil
	}
	t.Run("crash", func(t *testing.T) {
		p := openProfile(t)
		if err := p.SaveAppSettings(ctx, "demo", "MX", ""); err != nil {
			t.Fatal(err)
		}
		grants := review.RequiredGrants(edit.Playlist)
		if err := p.SaveSession(ctx, "u1", "MX", grants); err != nil {
			t.Fatal(err)
		}
		name := "Workout"
		plan, err := edit.Compile(edit.Draft{Target: edit.Playlist, Before: s, Operations: []edit.Operation{
			{Op: edit.OpEdit, Settings: edit.Settings{Name: &name}},
			{Op: edit.OpRemove, EntryID: "x", Ref: key},
		}, Final: []edit.Slot{{EntryID: "y"}}})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(review.Payload{Version: 1, Nonce: "nonce", Expires: claimTime.Add(30 * time.Minute), Scope: claimScope, Country: "MX", Grants: grants, Command: "playlist edit", Plan: plan})
		if err != nil {
			t.Fatal(err)
		}
		id = review.Digest(raw)
		if err := p.InsertProposal(ctx, claimScope, id, raw); err != nil {
			t.Fatal(err)
		}
		a := acceptance(p)
		a.Live = live
		r, err := review.Approve(ctx, a, id)
		if err != nil {
			t.Fatal(err)
		}
		r.Progress.Verified = []int{1}
		r.Progress.Pending = []int{2}
		if err := p.transition(ctx, r, r.Deadline, "recoverable"); err != nil {
			t.Fatal(err)
		}
		cp, err := p.Load(ctx, claimScope, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Delivered(ctx, cp, true); err != nil {
			t.Fatal(err)
		}
		if _, err := p.db.Exec(`CREATE TRIGGER fail BEFORE UPDATE OF state ON proposals WHEN NEW.state='stale' BEGIN SELECT RAISE(ABORT,'fault'); END`); err != nil {
			t.Fatal(err)
		}
		s.Name = name
		s.Entries[0].ItemID, s.Entries[1].ItemID = "y", "x"
		blocked, err := review.Retry(ctx, a, id)
		if err == nil || blocked.State != "checking" || len(blocked.Progress.Differences) != 1 || blocked.Progress.Differences[0].Expected != music.ItemID("x") {
			t.Fatal(blocked, err)
		}
	})
	s.Entries[0].ItemID, s.Entries[1].ItemID = "x", "y"
	p := openProfile(t)
	r, err := p.Load(ctx, claimScope, id)
	if err != nil || r.State != "stopped" || len(r.Progress.Verified) != 1 || p.CheckReports(ctx, claimScope) == nil {
		t.Fatal(r, err)
	}
	a := acceptance(p)
	a.Live = func(context.Context) (review.Observation, error) { t.Fatal("rechecked a closed ID"); return live(ctx) }
	for _, attempt := range []func(context.Context, review.Approval, string) (review.Proposal, error){review.Approve, review.Retry} {
		var required *review.InspectionRequired
		if _, err := attempt(ctx, a, id); !errors.As(err, &required) {
			t.Fatal(err)
		}
	}
	if err := p.Delivered(ctx, r, true); err != nil {
		t.Fatal(err)
	}
	if _, err := review.Retry(ctx, a, id); !errors.Is(err, review.ErrUnusable) {
		t.Fatal(err)
	}
}

func TestJ18AttemptedPending(t *testing.T) {
	isolate(t)
	db := openProfile(t)
	ctx := t.Context()
	id := seedClaim(t, db)
	a := acceptance(db)
	p, err := review.Approve(ctx, a, id)
	if err != nil {
		t.Fatal(err)
	}
	p.Progress.Verified = []int{1}
	p.Progress.Pending = []int{2}
	p.Progress.Attempts = []review.Attempt{{Changes: []int{1}}, {Changes: []int{2}}}
	if err := db.transition(ctx, p, p.Deadline, "recoverable"); err != nil {
		t.Fatal(err)
	}
	p, err = review.Inspect(ctx, db, claimScope, id, claimTime)
	if err != nil || db.Delivered(ctx, p, true) != nil {
		t.Fatal(err)
	}
	a.Live = func(context.Context) (review.Observation, error) {
		t.Fatal("reopened attempted request")
		return review.Observation{}, nil
	}
	if _, err := review.Retry(ctx, a, id); !errors.Is(err, review.ErrUnusable) {
		t.Fatal(err)
	}
}
