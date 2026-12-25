package edit

import (
	"slices"
	"strings"
	"testing"

	"tidal-cli/internal/music"
)

func TestCopySourceOrderAndSkips(t *testing.T) {
	s := music.Snapshot{ID: "other"}
	for i, id := range []string{"A", "V", "B", "B", "A", "C", "D"} {
		track := music.Track{ID: music.TrackID(id), ISRC: "shared"}
		e := music.Occurrence{PlaylistID: s.ID, Position: i + 1, Resource: track.ResourceKey(), Track: &track}
		switch id {
		case "V":
			e.Resource.Type = music.Videos
			e.Track = nil
		case "C":
			track.Availability = music.Unavailable
		case "D":
			e.AccessLimitation = "limited"
		}
		s.Entries = append(s.Entries, e)
	}
	for _, positions := range [][]int{{0}, {8}, {1, 1}} {
		if _, err := CopyEntries(s, positions); err == nil {
			t.Fatal(positions)
		}
	}
	positions := []int{7, 4, 2, 1, 6, 5, 3}
	entries, err := CopyEntries(s, positions)
	if err != nil || !slices.Equal(entries, s.Entries) || positions[0] != 7 {
		t.Fatal(err, entries)
	}
	insert := func(ts []music.Track) (PlanResult, error) {
		return Create(Settings{Name: new("copy"), Description: new(""), Visibility: new("UNLISTED")}, ts, false)
	}
	p, err := Copy(entries, false, insert)
	if err != nil || len(p.After.Entries) != 2 || p.After.Entries[0].Resource.ID != "A" || p.After.Entries[1].Resource.ID != "B" || len(p.Skips) != 5 {
		t.Fatal(p, err)
	}
	for i, reason := range []string{"not a track", "repeated input", "repeated input", "unavailable", "limited"} {
		pos := []int{2, 4, 5, 6, 7}[i]
		skip := p.Skips[i]
		if skip.Input != pos || skip.Entry != entries[pos-1] || !strings.Contains(skip.Reason, reason) {
			t.Fatal(skip)
		}
		if i == 0 || i >= 3 {
			if _, err := Copy([]music.Occurrence{skip.Entry}, true, insert); err == nil {
				t.Fatal(skip)
			}
		}
	}
}
