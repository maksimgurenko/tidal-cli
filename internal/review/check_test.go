package review

import (
	"context"
	"errors"
	"testing"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

type checkedPlaylist struct {
	LiveEvidence
	s music.Snapshot
}

func (e checkedPlaylist) Playlist(context.Context, music.PlaylistID) (music.Snapshot, error) {
	return e.s, nil
}

func TestJ13PreflightBindings(t *testing.T) {
	s := music.Snapshot{ID: "p", OwnerID: "u", Name: "Gym", Visibility: "PUBLIC", Revision: "old"}
	key := music.ResourceKey{Type: music.Tracks, ID: "a"}
	add := edit.Operation{Op: edit.OpAdd, Ref: key, KeepDuplicates: true}
	plan, err := edit.Compile(edit.Draft{Target: edit.Playlist, Before: s, Operations: []edit.Operation{add, add, {Op: edit.OpEdit, Settings: edit.Settings{Name: &s.Name}}}, Final: []edit.Slot{{Addition: 1}, {Addition: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	p := Proposal{Payload: Payload{Plan: plan, Scope: Scope{AccountID: "u"}, Country: "MX"}, Progress: &Progress{Verified: []int{1, 2}, Bindings: map[int]music.ItemID{1: "x", 2: "y"}, VerifiedRevision: "new"}}
	s.Revision = "new"
	s.Entries = []music.Occurrence{{Resource: key, ItemID: "x"}, {Resource: key, ItemID: "y"}}
	live := Observation{AccountID: "u", Country: "MX", Grants: RequiredGrants(edit.Playlist), Evidence: checkedPlaylist{s: s}}
	if err := p.compare(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	s.Entries[1].ItemID = "z"
	if err := p.compare(t.Context(), live); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	d := p.Progress.Differences[0]
	if d.Expected != music.ItemID("y") || d.Observed != music.ItemID("z") {
		t.Fatal(d)
	}
}

func TestE19ChangedRegion(t *testing.T) {
	p := Proposal{Payload: Payload{Scope: Scope{AccountID: "u"}, Country: "MX", Plan: edit.PlanResult{Target: edit.NewPlaylist}}, Progress: &Progress{}}
	if err := p.compare(t.Context(), Observation{AccountID: "u", Country: "US"}); !errors.Is(err, ErrStale) || p.Progress.Differences[0].Field != "country" {
		t.Fatal(err, p.Progress)
	}
}
