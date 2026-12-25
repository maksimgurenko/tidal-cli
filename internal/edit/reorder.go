package edit

import (
	"fmt"
	"slices"

	"tidal-cli/internal/music"
)

// Move resolves one-based positions against the original snapshot. Zero
// denotes the end, never an occurrence.
func Move(s music.Snapshot, positions []int, before int) (PlanResult, error) {
	n := len(s.Entries)
	if len(positions) == 0 || before < 0 || before > n {
		return PlanResult{}, fmt.Errorf("expected positions and a valid destination")
	}
	selected := make([]bool, n+1)
	for _, pos := range positions {
		if pos < 1 || pos > n || selected[pos] || pos == before {
			return PlanResult{}, fmt.Errorf("invalid, repeated or destination position %d", pos)
		}
		selected[pos] = true
	}
	var block, rest []int
	anchor := n - len(positions)
	for pos := 1; pos <= n; pos++ {
		if pos == before {
			anchor = len(rest)
		}
		if selected[pos] {
			block = append(block, pos)
		} else {
			rest = append(rest, pos)
		}
	}
	return reorder(s, slices.Insert(rest, anchor, block...), selected)
}

// TrackPositions returns the original slots that can participate in sort or shuffle.
func TrackPositions(s music.Snapshot) []int {
	var positions []int
	for i, e := range s.Entries {
		if e.Resource.Type == music.Tracks && e.Track != nil && e.AccessLimitation == "" && e.Track.Availability != music.Unavailable {
			positions = append(positions, i+1)
		}
	}
	return positions
}

func Sort(s music.Snapshot, order string) (PlanResult, error) {
	compare, err := music.TrackComparator(order)
	if err != nil {
		return PlanResult{}, err
	}
	positions := TrackPositions(s)
	slices.SortStableFunc(positions, func(a, b int) int { return compare(*s.Entries[a-1].Track, *s.Entries[b-1].Track) })
	return ArrangeTracks(s, positions)
}

// ArrangeTracks accepts a permutation of TrackPositions chosen by the caller.
func ArrangeTracks(s music.Snapshot, positions []int) (PlanResult, error) {
	slots := TrackPositions(s)
	if len(slots) != len(positions) {
		return PlanResult{}, fmt.Errorf("wrong track count")
	}
	movable := make([]bool, len(s.Entries)+1)
	final := make([]int, len(s.Entries))
	for i := range final {
		final[i] = i + 1
	}
	for _, pos := range slots {
		movable[pos] = true
	}
	seen := make([]bool, len(movable))
	for i, pos := range positions {
		if pos < 1 || pos >= len(movable) || !movable[pos] || seen[pos] {
			return PlanResult{}, fmt.Errorf("invalid track permutation at position %d", pos)
		}
		seen[pos] = true
		final[slots[i]-1] = pos
	}
	return reorder(s, final, movable)
}

// Use original positions as linked-list handles, with zero marking both
// ends. This counts even oversized reorders in linear time before Compile
// independently simulates the allowed requests by item ID.
func reorder(s music.Snapshot, final []int, movable []bool) (PlanResult, error) {
	if _, err := indexEntries(s); err != nil {
		return PlanResult{}, err
	}
	d := Draft{Target: Playlist, Before: s}
	prev, next := make([]int, len(final)+1), make([]int, len(final)+1)
	for i, pos := range final {
		next[i], prev[i+1] = i+1, i
		d.Final = append(d.Final, Slot{EntryID: s.Entries[pos-1].ItemID})
	}
	prev[0] = len(final)
	successor := 0
	for _, pos := range slices.Backward(final) {
		if movable[pos] && next[pos] != successor {
			e := s.Entries[pos-1]
			op := Operation{Op: OpMove, Ref: e.Resource, EntryID: e.ItemID}
			if successor != 0 {
				op.BeforeEntryID = s.Entries[successor-1].ItemID
			}
			d.Operations = append(d.Operations, op)
			next[prev[pos]], prev[next[pos]] = next[pos], prev[pos]
			prev[pos], next[pos] = prev[successor], successor
			next[prev[pos]], prev[successor] = pos, pos
		}
		successor = pos
	}
	return Compile(d)
}
