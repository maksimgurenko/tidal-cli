package edit

import (
	"reflect"
	"slices"
	"testing"

	"tidal-cli/internal/music"
)

// Same ordered linkage as music.orderedSnapshot, with an ID supplied for the final unknown item.
func removalSnapshot() music.Snapshot {
	a := &music.Track{ID: "A", Title: "Run", ISRC: "same"}
	b := &music.Track{ID: "B", ISRC: "same", Availability: music.Unavailable}
	c := &music.Track{ID: "C"}
	return music.Snapshot{ID: "P", Name: "Gym", Description: new(""), Visibility: "UNLISTED", OwnerID: "u", Revision: "rev", Entries: []music.Occurrence{
		{PlaylistID: "P", Position: 1, Resource: a.ResourceKey(), ItemID: "a1", Track: a},
		{PlaylistID: "P", Position: 2, Resource: b.ResourceKey(), ItemID: "b1", Track: b, AccessLimitation: "restricted"},
		{PlaylistID: "P", Position: 3, Resource: a.ResourceKey(), ItemID: "a2", Track: a},
		{PlaylistID: "P", Position: 4, Resource: c.ResourceKey(), ItemID: "c1", Track: c},
		{PlaylistID: "P", Position: 5, Resource: music.ResourceKey{Type: music.Videos, ID: "A"}, ItemID: "v1", Other: &music.Media{Title: "Run"}},
		{PlaylistID: "P", Position: 6, Resource: music.ResourceKey{Type: "future", ID: "A"}, ItemID: "f1"},
	}}
}

func TestE06E07D04Remove(t *testing.T) {
	for _, tc := range []struct {
		name         string
		size         int
		intent       Remove
		remove, keep []int
	}{
		{"second A by position", 4, Remove{PlaylistID: "P", Positions: []int{3}}, []int{3}, []int{1, 2, 4}},
		{"second A by entry", 4, Remove{PlaylistID: "P", Entry: "a2"}, []int{3}, []int{1, 2, 4}},
		{"original positions", 4, Remove{PlaylistID: "P", Positions: []int{2, 4}}, []int{2, 4}, []int{1, 3}},
		{"restricted by ID", 6, Remove{PlaylistID: "P", Entry: "b1"}, []int{2}, []int{1, 3, 4, 5, 6}},
		{"mixed media", 6, Remove{PlaylistID: "P", Positions: []int{5, 3}}, []int{3, 5}, []int{1, 2, 4, 6}},
		{"last survivor removed", 1, Remove{PlaylistID: "P", Entry: "a1"}, []int{1}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, original := removalSnapshot(), removalSnapshot()
			input.Entries, original.Entries = input.Entries[:tc.size], original.Entries[:tc.size]
			positions := slices.Clone(tc.intent.Positions)
			got, err := Plan(tc.intent, []music.Snapshot{input})
			if err != nil {
				t.Fatal(err)
			}
			if !input.Equal(original) || !got.Before.Equal(original) || !slices.Equal(tc.intent.Positions, positions) {
				t.Fatal("changed input or before snapshot")
			}
			if len(got.Skips) != 0 || len(got.Selected) != len(tc.remove) {
				t.Fatalf("unexpected selection %+v", got)
			}
			for i, pos := range tc.remove {
				if !got.Selected[i].Equal(original.Entries[pos-1]) {
					t.Errorf("wrong occurrence at index %d: %+v", i, got.Selected[i])
				}
			}
			want := original
			want.Entries = []music.Occurrence{}
			for i, pos := range tc.keep {
				entry := original.Entries[pos-1]
				entry.Position = i + 1
				want.Entries = append(want.Entries, entry)
			}
			if !got.After.Equal(want) {
				t.Errorf("after %+v, want %+v", got.After, want)
			}
		})
	}
}

func TestE07RejectUnsafeRemoval(t *testing.T) {
	valid := Remove{PlaylistID: "P", Entry: "a2"}
	check := func(t *testing.T, intent Remove, snapshots []music.Snapshot) {
		t.Helper()
		if got, err := Plan(intent, snapshots); err == nil || !reflect.DeepEqual(got, PlanResult{}) {
			t.Fatalf("got plan %+v, error %v", got, err)
		}
	}
	s := removalSnapshot()
	check(t, valid, nil)
	check(t, valid, []music.Snapshot{s, s})
	for _, intent := range []Remove{
		{Entry: "a2"},
		{PlaylistID: "Q", Entry: "a2"},
		{PlaylistID: "P"},
		{PlaylistID: "P", Entry: "A"},
		{PlaylistID: "P", Entry: "foreign"},
		{PlaylistID: "P", Positions: []int{3}, Entry: "a2"},
		{PlaylistID: "P", Positions: []int{2, 2}},
		{PlaylistID: "P", Positions: []int{0}},
		{PlaylistID: "P", Positions: []int{-1}},
		{PlaylistID: "P", Positions: []int{2, 7}},
	} {
		check(t, intent, []music.Snapshot{s})
	}
	for name, change := range map[string]func([]music.Occurrence){
		"duplicate entry":  func(e []music.Occurrence) { e[0].ItemID = "a2" },
		"missing survivor": func(e []music.Occurrence) { e[5].ItemID = "" },
		"missing selected": func(e []music.Occurrence) { e[2].ItemID = "" },
		"missing type":     func(e []music.Occurrence) { e[2].Resource.Type = "" },
		"missing ID":       func(e []music.Occurrence) { e[2].Resource.ID = "" },
		"foreign playlist": func(e []music.Occurrence) { e[2].PlaylistID = "Q" },
		"filtered order":   func(e []music.Occurrence) { e[1].Position = 3 },
	} {
		t.Run(name, func(t *testing.T) {
			s := removalSnapshot()
			change(s.Entries)
			check(t, valid, []music.Snapshot{s})
		})
	}
}
