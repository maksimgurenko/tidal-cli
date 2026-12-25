package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

type previewCatalog struct {
	approvalReads
	tracks map[music.ResourceKey]*music.Track
}

func (c previewCatalog) Eligibility(_ context.Context, key music.ResourceKey) (music.Track, error) {
	return *c.tracks[key], nil
}

func TestJ01J02Freeze(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := t.Context()
	p, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { p.Close() }()
	now := time.Unix(1000, 123)
	scope := review.Scope{ClientID: "demo", AccountID: "u1"}
	policy := review.Policy{MaxEntries: 100, MaxRequests: 25, Require: func(...string) error { return nil }}
	env := review.Environment{Scope: scope, Country: "MX", Grants: review.RequiredGrants(edit.NewPlaylist), Store: p, Now: func() time.Time { return now }, Policy: policy}
	name, desc, vis := "Gym", "", "UNLISTED"
	draft := edit.Draft{Target: edit.NewPlaylist, Operations: []edit.Operation{{Op: edit.OpCreate, Settings: edit.Settings{Name: &name, Description: &desc, Visibility: &vis}}}}
	intent := review.Intent{Command: "playlist create", Target: edit.NewPlaylist, Duplicates: "keep", Report: json.RawMessage(`{"label":"untrusted"}`), Plan: func(music.Snapshot) (edit.PlanResult, error) { return edit.Compile(draft) }}
	catalog := previewCatalog{tracks: map[music.ResourceKey]*music.Track{}}
	env.Evidence = catalog
	for i := range 52 {
		tr := &music.Track{ID: music.TrackID(fmt.Sprint(i)), Region: "MX", Availability: music.Available}
		catalog.tracks[tr.ResourceKey()] = tr
		draft.Operations = append(draft.Operations, edit.Operation{Op: edit.OpAdd, Track: tr, Ref: tr.ResourceKey(), KeepDuplicates: true})
		draft.Final = append(draft.Final, edit.Slot{Addition: i + 2})
		intent.Inputs = append(intent.Inputs, tr.ResourceKey())
	}
	count := func(want int) {
		t.Helper()
		var n int
		if err := p.db.QueryRow("SELECT count(*) FROM proposals").Scan(&n); err != nil || n != want {
			t.Fatal(err, n)
		}
	}
	for _, g := range []review.Policy{
		{Require: policy.Require, MaxEntries: 51, MaxRequests: 25},
		{Require: policy.Require, MaxEntries: 100, MaxRequests: 2},
		{Require: func(ops ...string) error {
			if ops[0] == "playlist add" {
				return errors.New("disabled")
			}
			return nil
		}, MaxEntries: 100, MaxRequests: 25},
	} {
		env.Policy = g
		if _, err := review.Preview(ctx, env, intent); err == nil {
			t.Fatal("gate bypass")
		}
	}
	env.Policy = policy
	draft.Operations[2].Track.Availability = music.UnknownAvailability
	if _, err := review.Preview(ctx, env, intent); err == nil {
		t.Fatal("unknown eligibility")
	}
	draft.Operations[2].Track.Availability = music.Available
	count(0)
	a, err := review.Preview(ctx, env, intent)
	if err != nil {
		t.Fatal(err)
	}
	b, err := review.Preview(ctx, env, intent)
	if err != nil || len(a.ID) != 64 || a.ID == b.ID || a.Nonce == b.Nonce {
		t.Fatal(err, a.ID, b.ID)
	}
	name = "changed"
	p.Close()
	p, err = Open(ctx)
	env.Store = p
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Load(ctx, scope, a.ID)
	if err != nil || got.Plan.After.Name != "Gym" || got.Deadline.Location() != time.UTC || !got.Deadline.Equal(now.Add(30*time.Minute)) || len(got.Plan.Changes) != 53 || len(got.Plan.Requests) != 3 || len(got.Plan.Requests[1].After.Entries) != 50 || got.Inputs[51].ID != "51" || string(got.Report) != string(intent.Report) || got.Plan.Validate() != nil {
		t.Fatal(got, err)
	}
	if _, err := p.Load(ctx, review.Scope{ClientID: "demo", AccountID: "other"}, a.ID); !errors.Is(err, review.ErrUnusable) {
		t.Fatal(err)
	}
	if _, err := p.db.Exec("UPDATE proposals SET inspection=1 WHERE id=?", a.ID); err != nil {
		t.Fatal(err)
	}
	var required *review.InspectionRequired
	if _, err := review.Preview(ctx, env, intent); !errors.As(err, &required) || required.ID != a.ID {
		t.Fatal(err)
	}
	if _, err := p.db.Exec("UPDATE proposals SET payload=(SELECT payload FROM proposals WHERE id=?) WHERE id=?", b.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Load(ctx, scope, a.ID); !errors.Is(err, review.ErrUnusable) {
		t.Fatal(err)
	}
	count(2)
}

func TestJ06NoOp(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := t.Context()
	p, err := Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	env := review.Environment{Scope: review.Scope{ClientID: "demo", AccountID: "u1"}, Country: "MX", Grants: review.RequiredGrants(edit.Collection), Store: p, Policy: review.Policy{MaxEntries: 100, MaxRequests: 25, Require: func(...string) error { return nil }}}
	got, err := review.Preview(ctx, env, review.Intent{Command: "collection save", Target: edit.Collection, Plan: func(music.Snapshot) (edit.PlanResult, error) {
		return edit.Compile(edit.Draft{Target: edit.Collection, Skips: []edit.Skip{{Input: 1, Reason: "already saved"}}})
	}})
	var n int
	if err != nil || got.ID != "" || len(got.Plan.Skips) != 1 || p.db.QueryRow("SELECT count(*) FROM proposals").Scan(&n) != nil || n != 0 {
		t.Fatal(err, got, n)
	}
}
