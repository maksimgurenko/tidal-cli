package edit

import (
	"fmt"
	"slices"

	"tidal-cli/internal/music"
)

func Create(settings Settings, tracks []music.Track, keep bool) (PlanResult, error) {
	if settings.Name == nil || len([]rune(*settings.Name)) > 250 || settings.Description == nil || len([]rune(*settings.Description)) > 500 {
		return PlanResult{}, fmt.Errorf("playlist name must have 1–250 characters and description at most 500")
	}
	return insert(Draft{Target: NewPlaylist, Operations: []Operation{{Op: OpCreate, Settings: settings}}}, tracks, 1, keep)
}

// Add inserts before an original one-based position. Length plus one appends.
func Add(before music.Snapshot, tracks []music.Track, at int, keep bool) (PlanResult, error) {
	return insert(Draft{Target: Playlist, Before: before}, tracks, at, keep)
}

func insert(d Draft, tracks []music.Track, at int, keep bool) (PlanResult, error) {
	entries := d.Before.Entries
	if at < 1 || at > len(entries)+1 {
		return PlanResult{}, fmt.Errorf("insertion position must be between 1 and %d", len(entries)+1)
	}
	return Compile(insertTracks(d, tracks, at, keep))
}

func insertTracks(d Draft, tracks []music.Track, at int, keep bool) Draft {
	var anchor music.ItemID
	if at <= len(d.Before.Entries) {
		anchor = d.Before.Entries[at-1].ItemID
	}
	present := map[music.ResourceKey]bool{}
	for _, e := range d.Before.Entries {
		present[e.Resource] = true
	}
	seen := map[music.ResourceKey]bool{}
	var inserted []Slot
	for i, t := range tracks {
		ref := t.ResourceKey()
		if !keep && (present[ref] || seen[ref]) {
			reason := "already present"
			if seen[ref] {
				reason = "repeated input"
			}
			d.Skips = append(d.Skips, Skip{Input: i + 1, Entry: music.Occurrence{Resource: ref}, Reason: reason})
		} else {
			d.Operations = append(d.Operations, Operation{Op: OpAdd, Ref: ref, Track: &t, BeforeEntryID: anchor, KeepDuplicates: keep})
			inserted = append(inserted, Slot{Addition: len(d.Operations)})
		}
		seen[ref] = true
	}
	d.Final = slices.Insert(OriginalSlots(d.Before), at-1, inserted...)
	return d
}
