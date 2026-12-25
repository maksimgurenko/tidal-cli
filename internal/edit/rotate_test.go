package edit

import (
	"fmt"
	"slices"
	"testing"

	"tidal-cli/internal/music"
)

func TestI03DedupeVersions(t *testing.T) {
	s := removalSnapshot()
	for i, version := range []string{"original", "live", "original", "remix"} {
		s.Entries[i].Track.Version = version
		s.Entries[i].Track.ISRC = "same"
	}
	p, err := Dedupe(s)
	if err != nil || len(p.Changes) != 1 || p.Changes[0].EntryID != "a2" || !slices.Equal(OriginalSlots(p.After), []Slot{{EntryID: "a1"}, {EntryID: "b1"}, {EntryID: "c1"}, {EntryID: "v1"}, {EntryID: "f1"}}) {
		t.Fatal(p, err)
	}
}

func TestI08FixedCap(t *testing.T) {
	s := music.Snapshot{ID: "P"}
	for i := 1; i <= 30; i++ {
		track := &music.Track{ID: music.TrackID(fmt.Sprint(i))}
		s.Entries = append(s.Entries, music.Occurrence{PlaylistID: s.ID, Position: i, ItemID: music.ItemID(fmt.Sprint("e", i)), Track: track, Resource: track.ResourceKey()})
	}
	tracks := []music.Track{{ID: "1"}, {ID: "A"}, {ID: "A"}, {ID: "B"}, {ID: "C"}, {ID: "D"}, {ID: "E"}}
	p, err := Rotate(s, tracks, 30, []int{1, 2}, false)
	if err != nil || len(p.After.Entries) != 30 || len(p.Changes) != 10 || len(p.Requests) != 2 || len(p.Requests[0].After.Entries) != 35 || len(p.Skips) != 2 || p.Skips[0].Reason != "already present" || p.Skips[1].Reason != "repeated input" {
		t.Fatal(err, p)
	}
	for i, id := range []string{"A", "B", "C", "D", "E"} {
		add, remove := p.Changes[i], p.Changes[i+5]
		if add.Op != OpAdd || add.Request != 1 || add.Ref.ID != id || remove.Op != OpRemove || remove.Request != 2 || remove.EntryID != s.Entries[i+2].ItemID || p.After.Entries[i+25].Resource.ID != id {
			t.Fatal(add, remove, p.After)
		}
	}
}

func TestI08ProtectOriginalOccurrences(t *testing.T) {
	s := removalSnapshot()
	tracks := []music.Track{{ID: "A"}, {ID: "A"}}
	p, err := Rotate(s, tracks, 6, []int{1}, true)
	if err != nil || len(p.Changes) != 4 || !p.Changes[0].KeepDuplicates || p.Changes[2].EntryID != "a2" || p.Changes[3].EntryID != "c1" || !slices.Equal(OriginalSlots(p.After)[:4], []Slot{{EntryID: "a1"}, {EntryID: "b1"}, {EntryID: "v1"}, {EntryID: "f1"}}) {
		t.Fatal(err, p)
	}
	for _, protect := range [][]int{{1, 3}, {7}, {1, 1}} {
		if _, err := Rotate(s, tracks, 6, protect, true); err == nil {
			t.Fatal(protect)
		}
	}
}
