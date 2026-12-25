package music

import (
	"fmt"
	"testing"
)

func TestI01I02DuplicateGroups(t *testing.T) {
	var s Snapshot
	for i, v := range []struct{ id, code string }{
		{"A", "shared"}, {"live", "shared"}, {"remix", "own"}, {"A", "shared"}, {"B", "same"}, {"B", "same"}, {"C", ""}, {"D", " "}, {"A", "shared"},
	} {
		track := &Track{ID: TrackID(v.id), ISRC: v.code}
		s.Entries = append(s.Entries, Occurrence{Resource: track.ResourceKey(), Track: track, Position: i + 1, ItemID: ItemID(fmt.Sprintf("e%d", i+1))})
	}
	s.Entries = append(s.Entries, Occurrence{Resource: ResourceKey{Type: Videos, ID: "A"}, Position: 10})
	groups := FindDuplicates(s, "id")
	if len(groups) != 2 || groups[0].Value != "A" || *groups[0].Extra != 2 || groups[1].Value != "B" || *groups[1].Extra != 1 {
		t.Fatal(groups)
	}
	for i, pos := range []int{1, 4, 9} {
		if !groups[0].Entries[i].Equal(s.Entries[pos-1]) {
			t.Fatal(groups)
		}
	}
	possible := FindDuplicates(s, "isrc")
	if len(possible) != 1 || possible[0].Value != "shared" || possible[0].Extra != nil || len(possible[0].Entries) != 4 || possible[0].Entries[1].Resource.ID != "live" {
		t.Fatal(possible)
	}
	s.Entries[1].Track = nil
	if got := FindDuplicates(s, "isrc"); len(got) != 0 {
		t.Fatal(got)
	}
}
