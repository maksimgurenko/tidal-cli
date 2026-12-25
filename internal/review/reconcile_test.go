package review

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

func verificationPlan(t *testing.T, d edit.Draft) Proposal {
	t.Helper()
	plan, err := edit.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	p := Proposal{Payload: Payload{Scope: Scope{AccountID: "u"}, Plan: plan}, Progress: &Progress{}, State: "in-flight"}
	for _, c := range plan.Changes {
		if c.Request == 1 {
			p.Progress.Unverified = append(p.Progress.Unverified, c.Number)
		} else {
			p.Progress.Pending = append(p.Progress.Pending, c.Number)
		}
	}
	return p
}

func TestJ14J17J19Attribution(t *testing.T) {
	a := music.ResourceKey{Type: music.Tracks, ID: "a"}
	b := music.ResourceKey{Type: music.Tracks, ID: "b"}
	old := music.Occurrence{PlaylistID: "p", ItemID: "old", Resource: b, Position: 1}
	x := music.Occurrence{Resource: a, ItemID: "x"}
	y := music.Occurrence{Resource: a, ItemID: "y"}
	z := music.Occurrence{Resource: b, ItemID: "z"}
	s := music.Snapshot{ID: "p", Name: "Gym", Visibility: "PUBLIC", OwnerID: "u", Entries: []music.Occurrence{old}}
	for _, tc := range []struct {
		name             string
		second           music.ResourceKey
		got              []music.Occurrence
		response         Response
		state            string
		verified, failed []int
	}{
		{"optional", a, []music.Occurrence{x, y, old}, Response{}, "recoverable", []int{1, 2}, nil},
		{"missing IDs", a, []music.Occurrence{x, y, old}, Response{Added: []Added{{Ref: a}, {Ref: a}}}, "recoverable", []int{1, 2}, nil},
		{"skip", b, []music.Occurrence{x, old}, Response{Skipped: []Skipped{{b, "NOT_FOUND"}}}, "partial", []int{1}, []int{2}},
		{"present", b, []music.Occurrence{x, old}, Response{Skipped: []Skipped{{b, "ALREADY_PRESENT"}}}, "partial", []int{1}, []int{2}},
		{"false present", a, []music.Occurrence{old}, Response{Skipped: []Skipped{{a, "ALREADY_PRESENT"}}}, "unverified", nil, nil},
		{"ambiguous", a, []music.Occurrence{x, old}, Response{Skipped: []Skipped{{a, "NOT_FOUND"}}}, "unverified", nil, nil},
		{"unknown", b, []music.Occurrence{x, old}, Response{}, "unverified", []int{1}, nil},
		{"wrong anchor", a, []music.Occurrence{old, x, y}, Response{}, "unverified", nil, nil},
		{"recycled", b, []music.Occurrence{x, old, old}, Response{}, "unverified", nil, nil},
		{"same ID", a, []music.Occurrence{x, x, old}, Response{}, "unverified", nil, nil},
		{"swapped", a, []music.Occurrence{y, x, old}, Response{Added: []Added{{a, "x"}, {a, "y"}}}, "unverified", nil, nil},
		{"wrong order", b, []music.Occurrence{z, x, old}, Response{}, "unverified", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			add := edit.Operation{Op: edit.OpAdd, BeforeEntryID: "old", Ref: a}
			other := add
			other.Ref = tc.second
			p := verificationPlan(t, edit.Draft{Target: edit.Playlist, Before: s, Operations: []edit.Operation{add, other, {Op: edit.OpRemove, EntryID: "old", Ref: b}}, Final: []edit.Slot{{Addition: 1}, {Addition: 2}}})
			got := s
			got.Entries = tc.got
			err := p.readback(t.Context(), checkedPlaylist{s: got}, p.Plan.Requests[0], tc.response)
			g := p.Progress
			if (err != nil) != (tc.state == "unverified") || !g.Valid(3) || p.Disposition() != tc.state || !slices.Equal(g.Verified, tc.verified) || !slices.Equal(g.Failed, tc.failed) || !slices.Equal(g.Pending, []int{3}) {
				t.Fatal(err, g)
			}
			if tc.state == "recoverable" && (g.Bindings[1] != "x" || g.Bindings[2] != "y") {
				t.Fatal(g)
			}
		})
	}
}

func TestJ14PartitionBoundaries(t *testing.T) {
	for count := 1; count <= edit.MaxEntries; count++ {
		d := edit.Draft{Target: edit.Playlist, Before: music.Snapshot{ID: "p", Name: "Gym", Visibility: "PUBLIC", OwnerID: "u"}}
		for i := 1; i <= count; i++ {
			d.Operations = append(d.Operations, edit.Operation{Op: edit.OpAdd, Ref: music.ResourceKey{Type: music.Tracks, ID: fmt.Sprint(i)}})
			d.Final = append(d.Final, edit.Slot{Addition: i})
		}
		p := verificationPlan(t, d)
		g := p.Progress
		for _, r := range p.Plan.Requests {
			got := r.After
			got.Entries = slices.Clone(got.Entries)
			for i := range got.Entries {
				got.Entries[i].ItemID = music.ItemID(fmt.Sprint(i + 1))
			}
			if err := p.readback(t.Context(), checkedPlaylist{s: got}, r, Response{}); err != nil || !g.Valid(count) || len(g.Bindings) != r.Last || len(g.Verified) != r.Last {
				t.Fatal(count, err, g)
			}
			if r.Last < count {
				g.Unverified = g.Pending
				g.Pending = nil
			}
		}
	}
}

type ownedFixture struct {
	Evidence
	keys []music.ResourceKey
	err  error
}

func (o ownedFixture) Owned(context.Context) ([]music.ResourceKey, error) { return o.keys, o.err }

func TestJ09MoveDelete(t *testing.T) {
	key := music.ResourceKey{Type: music.Tracks, ID: "a"}
	s := music.Snapshot{ID: "p", Name: "Gym", Visibility: "PUBLIC", OwnerID: "u", Entries: []music.Occurrence{
		{PlaylistID: "p", ItemID: "x", Position: 1, Resource: key}, {PlaylistID: "p", ItemID: "y", Position: 2, Resource: key},
	}}
	p := verificationPlan(t, edit.Draft{Target: edit.Playlist, Before: s, Operations: []edit.Operation{{Op: edit.OpMove, EntryID: "x", Ref: key}}, Final: []edit.Slot{{EntryID: "y"}, {EntryID: "x"}}})
	r := p.Plan.Requests[0]
	if p.readback(t.Context(), checkedPlaylist{s: s}, r, Response{Status: 200}) == nil || p.Progress.Differences[0].Expected != music.ItemID("y") {
		t.Fatal(p.Progress)
	}
	if err := p.readback(t.Context(), checkedPlaylist{s: r.After}, r, Response{}); err != nil {
		t.Fatal(err)
	}
	p = verificationPlan(t, edit.Draft{Target: edit.Playlist, Before: s, Operations: []edit.Operation{{Op: edit.OpDelete}}})
	for _, tc := range []ownedFixture{{err: ErrAccess}, {keys: []music.ResourceKey{{Type: music.Playlists, ID: "p"}}}, {}} {
		if err := p.readback(t.Context(), tc, p.Plan.Requests[0], Response{}); (err == nil) != (tc.keys == nil && tc.err == nil) {
			t.Fatal(err, tc)
		}
	}
}

func TestJ09PartialRemoval(t *testing.T) {
	key := music.ResourceKey{Type: music.Tracks, ID: "a"}
	s := music.Snapshot{ID: "p", Name: "Gym", Visibility: "PUBLIC", OwnerID: "u", Entries: []music.Occurrence{
		{PlaylistID: "p", ItemID: "x", Position: 1, Resource: key}, {PlaylistID: "p", ItemID: "y", Position: 2, Resource: key},
	}}
	p := verificationPlan(t, edit.Draft{Target: edit.Playlist, Before: s, Operations: []edit.Operation{{Op: edit.OpRemove, EntryID: "x", Ref: key}, {Op: edit.OpRemove, EntryID: "y", Ref: key}}})
	s.Entries = s.Entries[:1]
	if p.readback(t.Context(), checkedPlaylist{s: s}, p.Plan.Requests[0], Response{}) == nil || !slices.Equal(p.Progress.Verified, []int{2}) || !slices.Equal(p.Progress.Unverified, []int{1}) {
		t.Fatal(p.Progress)
	}
}
