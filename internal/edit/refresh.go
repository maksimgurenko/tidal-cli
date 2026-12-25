package edit

import (
	"fmt"

	"tidal-cli/internal/music"
)

// RefreshPositions rejects impossible counts before fetching suggestions
// for every seed. Replace still validates the complete simulation.
func RefreshPositions(s music.Snapshot, protected []int, count int) ([]int, error) {
	positions, err := EligiblePositions(s, protected)
	if err != nil {
		return nil, err
	}
	if count <= 0 || count > len(positions) {
		return nil, fmt.Errorf("refresh needs %d slots, only %d eligible", count, len(positions))
	}
	if len(s.Entries) >= MaxEntries || count > MaxRequests/2 {
		return nil, &LimitError{Entries: len(s.Entries) + 1, Requests: 2 * count}
	}
	return positions[:count], nil
}
