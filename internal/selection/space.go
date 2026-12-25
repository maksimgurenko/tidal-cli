package selection

import (
	"slices"

	"tidal-cli/internal/music"
)

// Search the flattened output, restricting each slot to its section. Visiting
// ranks in order makes the first optimum the lexicographically smallest.
func space(ranks [][]int, credits [][]music.ArtistID, b *budget) bool {
	var slots []int
	for j, section := range ranks {
		for range section {
			slots = append(slots, j)
		}
	}
	used := make([]bool, len(credits))
	order := make([]int, len(slots))
	best := make([]int, len(slots))
	fewest := len(slots) + 1
	var visit func(int, int) bool
	visit = func(pos, pairs int) bool {
		if !b.visit() {
			return false
		}
		if pairs >= fewest {
			return true
		}
		if pos == len(slots) {
			fewest = pairs
			copy(best, order)
			return true
		}
		for _, i := range ranks[slots[pos]] {
			if used[i] {
				continue
			}
			next := pairs
			if pos > 0 {
				for _, id := range credits[order[pos-1]] {
					if id != "" && slices.Contains(credits[i], id) {
						next++
						break
					}
				}
			}
			used[i] = true
			order[pos] = i
			if !visit(pos+1, next) {
				return false
			}
			if fewest == 0 {
				return true
			}
			used[i] = false
		}
		return true
	}
	if !visit(0, 0) {
		return false
	}
	for _, section := range ranks {
		copy(section, best)
		best = best[len(section):]
	}
	return true
}
