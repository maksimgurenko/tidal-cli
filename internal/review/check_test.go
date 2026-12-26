package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

func TestStoredPlanChecksEveryBatch(t *testing.T) {
	s := music.Snapshot{ID: "p"}
	for i := 1; i <= 51; i++ {
		s.Entries = append(s.Entries, music.Occurrence{PlaylistID: s.ID, Position: i, ItemID: music.ItemID(fmt.Sprint(i)), Resource: music.ResourceKey{Type: music.Tracks, ID: "a"}})
	}
	plan, err := edit.Clear(s)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(Proposal{Payload: Payload{Plan: plan}, State: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	var p Proposal
	if err := json.Unmarshal(raw, &p); err != nil || !p.canAdvance() {
		t.Fatal(err)
	}
	p.Plan.Changes[50].EntryID = music.ItemID(strings.Repeat("x", 37))
	if p.canAdvance() {
		t.Fatal("accepted unrepresentable second request")
	}
}

func TestKnownUnavailableAutomaticSlot(t *testing.T) {
	track := music.Track{ID: "a", Availability: music.Available}
	s := music.Snapshot{ID: "p", Name: "Gym", OwnerID: "u", Visibility: "PUBLIC", Entries: []music.Occurrence{{PlaylistID: "p", Position: 1, ItemID: "x", Resource: track.ResourceKey(), Track: &track}}}
	plan, err := edit.Clear(s)
	if err != nil {
		t.Fatal(err)
	}
	other := track
	other.Availability = music.Unavailable
	s.Entries[0].Track = &other
	live := Observation{AccountID: "u", Country: "MX", Grants: RequiredGrants(edit.Playlist), Evidence: checkedPlaylist{s: s}}
	for _, command := range []string{"playlist sort", "playlist shuffle", "playlist refresh", "playlist rotate", "playlist remove"} {
		p := Proposal{Payload: Payload{Plan: plan, Command: command, Scope: Scope{AccountID: "u"}, Country: "MX"}, Progress: &Progress{}}
		err := p.compare(t.Context(), live)
		if command == "playlist remove" && err != nil || command != "playlist remove" && !errors.Is(err, ErrStale) {
			t.Fatal(command, err)
		}
	}
}
