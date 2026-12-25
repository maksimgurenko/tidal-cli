package edit

import (
	"fmt"
	"slices"

	"tidal-cli/internal/music"
)

// Remove selects original positions or one exact occurrence in a playlist.
type Remove struct {
	PlaylistID music.PlaylistID
	Positions  []int
	Entry      music.ItemID
}

type PlanResult struct {
	Before   music.Snapshot
	Selected []music.Occurrence
	Skips    []Skip
	After    music.Snapshot
}

type Skip struct {
	Entry  music.Occurrence
	Reason string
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

	// Verification needs the identities of survivors as well as removals.
	seen := make(map[music.ItemID]bool, len(before.Entries))
	for i, e := range before.Entries {
		if e.PlaylistID != before.ID || e.Position != i+1 {
			return PlanResult{}, fmt.Errorf("wrong playlist or position at entry %d", i+1)
		}
		if e.ItemID == "" || e.Resource.Type == "" || e.Resource.ID == "" {
			return PlanResult{}, fmt.Errorf("missing identity at position %d", e.Position)
		}
		if seen[e.ItemID] {
			return PlanResult{}, fmt.Errorf("ambiguous entry ID %q", e.ItemID)
		}
		seen[e.ItemID] = true
		if e.ItemID == intent.Entry {
			selected[i] = true
		}
	}
	if intent.Entry != "" && !seen[intent.Entry] {
		return PlanResult{}, fmt.Errorf("entry ID %q absent from playlist %q", intent.Entry, before.ID)
	}

	result := PlanResult{Before: before, After: before}
	result.Before.Entries = slices.Clone(before.Entries)
	result.After.Entries = make([]music.Occurrence, 0, len(before.Entries))
	for i, e := range before.Entries {
		if selected[i] {
			result.Selected = append(result.Selected, e)
			continue
		}
		e.Position = len(result.After.Entries) + 1
		result.After.Entries = append(result.After.Entries, e)
	}
	return result, nil
}
