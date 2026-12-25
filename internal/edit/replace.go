package edit

import (
	"fmt"

	"tidal-cli/internal/music"
)

// Replacement selects one original occurrence by position or entry ID.
type Replacement struct {
	Position int
	Entry    music.ItemID
	With     music.Track
}

// Replace takes pairs in original playlist order. Each insertion and removal
// occupies its own request so review must bind the new ID before removing.
func Replace(before music.Snapshot, pairs []Replacement) (PlanResult, error) {
	positions, err := indexEntries(before)
	if err != nil {
		return PlanResult{}, err
	}
	d := Draft{Target: Playlist, Before: before, Final: OriginalSlots(before)}
	previous := 0
	for _, pair := range pairs {
		pos := pair.Position
		if pair.Entry != "" {
			if pos != 0 {
				return PlanResult{}, fmt.Errorf("choose either position or entry ID")
			}
			pos = positions[pair.Entry]
			if pos == 0 {
				return PlanResult{}, fmt.Errorf("entry ID %q absent from playlist %q", pair.Entry, before.ID)
			}
		}
		if pos < 1 || pos > len(before.Entries) {
			return PlanResult{}, fmt.Errorf("position %d outside playlist of size %d", pos, len(before.Entries))
		}
		if pos <= previous {
			return PlanResult{}, fmt.Errorf("replacement positions must be distinct and increasing")
		}
		previous = pos
		old := before.Entries[pos-1]
		if old.Resource.Type != music.Tracks && old.Resource.Type != music.Videos {
			return PlanResult{}, fmt.Errorf("unsupported item at position %d", pos)
		}
		d.Final[pos-1] = Slot{Addition: len(d.Operations) + 1}
		d.Operations = append(d.Operations,
			Operation{Op: OpAdd, Ref: pair.With.ResourceKey(), Track: &pair.With, BeforeEntryID: old.ItemID, KeepDuplicates: true, Separate: true},
			Operation{Op: OpRemove, Ref: old.Resource, EntryID: old.ItemID, Separate: true})
	}
	return Compile(d)
}
