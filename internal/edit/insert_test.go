package edit

import (
	"fmt"
	"testing"

	"tidal-cli/internal/music"
)

func TestE04E05InsertionAnchor(t *testing.T) {
	s := music.Snapshot{ID: "p"}
	for i, id := range []string{"A", "B", "C"} {
		s.Entries = append(s.Entries, music.Occurrence{PlaylistID: s.ID, Position: i + 1, ItemID: music.ItemID("e" + id), Resource: music.ResourceKey{Type: music.Tracks, ID: id}})
	}
	for _, n := range []int{1, 50, 51} {
		tracks := make([]music.Track, n)
		for i := range tracks {
			tracks[i] = music.Track{ID: music.TrackID(fmt.Sprint(i)), ISRC: "same"}
		}
		for _, pos := range []int{2, 4} {
			p, err := Add(s, tracks, pos, false)
			if err != nil || len(p.Requests) != (n+49)/50 || len(p.After.Entries) != 3+n {
				t.Fatal(p, err)
			}
			var anchor music.ItemID
			if pos == 2 {
				anchor = "eB"
			}
			for i, c := range p.Changes {
				if c.BeforeEntryID != anchor || p.After.Entries[pos-1+i].Resource != tracks[i].ResourceKey() || c.Request != i/50+1 {
					t.Fatal(i, c)
				}
			}
			if p.After.Entries[0].ItemID != "eA" || p.After.Entries[pos-2].ItemID != s.Entries[pos-2].ItemID || pos == 2 && p.After.Entries[n+1].ItemID != "eB" {
				t.Fatal(p.After)
			}
		}
	}
	for _, pos := range []int{0, 5} {
		if _, err := Add(s, nil, pos, false); err == nil {
			t.Fatal(pos)
		}
	}
}
