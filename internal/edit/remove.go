package edit

import (
	"fmt"

	"tidal-cli/internal/music"
)

// Remove selects original positions or one exact occurrence in a playlist.
type Remove struct {
	PlaylistID music.PlaylistID
	Positions  []int
	Entry      music.ItemID
}

// Plan requires the complete unfiltered target. Selected entries retain their
// original positions in playlist order. Only survivors get new positions.
// As in music.Snapshot, callers must treat linked metadata as read-only.
func Plan(intent Remove, snapshots []music.Snapshot) (PlanResult, error) {
	if intent.PlaylistID == "" || len(snapshots) != 1 || snapshots[0].ID != intent.PlaylistID {
		return PlanResult{}, fmt.Errorf("expected one snapshot for target playlist %q", intent.PlaylistID)
	}
	if (len(intent.Positions) == 0) == (intent.Entry == "") {
		return PlanResult{}, fmt.Errorf("choose either positions or one entry ID")
	}

	before := snapshots[0]
	selected := make([]bool, len(before.Entries))
	for _, pos := range intent.Positions {
		if pos < 1 || pos > len(selected) {
			return PlanResult{}, fmt.Errorf("position %d outside playlist of size %d", pos, len(selected))
		}
		if selected[pos-1] {
			return PlanResult{}, fmt.Errorf("repeated position %d", pos)
		}
		selected[pos-1] = true
	}

	positions, err := indexEntries(before)
	if err != nil {
		return PlanResult{}, err
	}
	if intent.Entry != "" {
		pos := positions[intent.Entry]
		if pos == 0 {
			return PlanResult{}, fmt.Errorf("entry ID %q absent from playlist %q", intent.Entry, before.ID)
		}
		selected[pos-1] = true
	}
	d := Draft{Target: Playlist, Before: before}
	var removed []music.Occurrence
	for i, e := range before.Entries {
		if selected[i] {
			removed = append(removed, e)
			d.Operations = append(d.Operations, Operation{Op: OpRemove, EntryID: e.ItemID, Ref: e.Resource})
		} else {
			d.Final = append(d.Final, Slot{EntryID: e.ItemID})
		}
	}
	result, err := Compile(d)
	if err != nil {
		return PlanResult{}, err
	}
	result.Selected = removed
	return result, nil
}
