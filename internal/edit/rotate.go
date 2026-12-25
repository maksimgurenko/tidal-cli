package edit

import (
	"fmt"
	"slices"

	"tidal-cli/internal/music"
)

func Dedupe(s music.Snapshot) (PlanResult, error) {
	var positions []int
	for _, group := range music.FindDuplicates(s, "id") {
		for _, e := range group.Entries[1:] {
			positions = append(positions, e.Position)
		}
	}
	if len(positions) == 0 {
		return Compile(Draft{Target: Playlist, Before: s, Final: OriginalSlots(s)})
	}
	return Plan(Remove{PlaylistID: s.ID, Positions: positions}, []music.Snapshot{s})
}

// EligiblePositions returns accessible, unprotected tracks in original order.
func EligiblePositions(s music.Snapshot, protect []int) ([]int, error) {
	protected := make([]bool, len(s.Entries)+1)
	for _, pos := range protect {
		if pos < 1 || pos > len(s.Entries) || protected[pos] {
			return nil, fmt.Errorf("invalid or repeated protected position %d for playlist of size %d", pos, len(s.Entries))
		}
		protected[pos] = true
	}
	return slices.DeleteFunc(TrackPositions(s), func(pos int) bool { return protected[pos] }), nil
}

// Rotate freezes all appends first. Only original occurrences can be evicted.
func Rotate(s music.Snapshot, tracks []music.Track, limit int, protect []int, keep bool) (PlanResult, error) {
	if limit <= 0 {
		return PlanResult{}, fmt.Errorf("max-size must be positive")
	}
	eligible, err := EligiblePositions(s, protect)
	if err != nil {
		return PlanResult{}, err
	}
	d := insertTracks(Draft{Target: Playlist, Before: s}, tracks, len(s.Entries)+1, keep)
	need := len(d.Final) - limit
	if need <= 0 {
		return Compile(d)
	}
	if len(eligible) < need {
		return PlanResult{}, fmt.Errorf("max-size %d requires %d removals, only %d original entries eligible", limit, need, len(eligible))
	}
	removed := map[music.ItemID]bool{}
	for _, pos := range eligible[:need] {
		e := s.Entries[pos-1]
		removed[e.ItemID] = true
		d.Operations = append(d.Operations, Operation{Op: OpRemove, EntryID: e.ItemID, Ref: e.Resource})
	}
	d.Final = slices.DeleteFunc(d.Final, func(slot Slot) bool { return removed[slot.EntryID] })
	return Compile(d)
}
