package selection

import (
	"slices"
	"time"

	"tidal-cli/internal/music"
)

// All search ranks are indexes into the filtered, stably sorted pool.
func allocate(pool []eligible, sections []SectionResult, r Rules, credits [][]music.ArtistID, b *budget) [][]int {
	timed := sections[0].Target > 0
	goal := len(pool)
	if r.Count > 0 {
		goal = min(r.Count, goal)
	}
	if !timed && r.MaxPerArtist == 0 {
		prefix := make([]int, goal)
		for i := range prefix {
			prefix[i] = i
		}
		return [][]int{prefix}
	}

	current := make([][]int, len(sections))
	lengths := make([]time.Duration, len(sections))
	remaining := make([]time.Duration, len(sections))
	if timed {
		for _, c := range pool {
			for _, j := range c.options {
				remaining[j] += *c.Track.Duration
			}
		}
	}
	counts := artistCounts{}
	var best [][]int
	var bestScore score
	bound := newScore(len(sections))
	var visit func(int) bool
	visit = func(i int) bool {
		if !b.visit() {
			return false
		}
		if timed {
			bound.optimistic(sections, lengths, remaining)
			if best != nil && !bound.better(bestScore, current, best) {
				return true
			}
		} else if best != nil && min(goal, len(current[0])+len(pool)-i) <= len(best[0]) {
			// Include-first traversal already found the earliest tied prefix.
			return true
		}
		if i == len(pool) || !timed && len(current[0]) == goal {
			best = make([][]int, len(current))
			for j := range current {
				best[j] = slices.Clone(current[j])
			}
			if timed {
				bestScore = bound
				bound = newScore(len(sections))
			}
			return true
		}

		c := pool[i]
		var d time.Duration
		if timed {
			d = *c.Track.Duration
			for _, j := range c.options {
				remaining[j] -= d
			}
		}
		if !counts.blocked(credits[i], r.MaxPerArtist) {
			counts.add(credits[i], 1)
			for _, j := range c.options {
				current[j] = append(current[j], i)
				lengths[j] += d
				if !visit(i + 1) {
					return false
				}
				lengths[j] -= d
				current[j] = current[j][:len(current[j])-1]
			}
			counts.add(credits[i], -1)
		}
		if !visit(i + 1) {
			return false
		}
		for _, j := range c.options {
			remaining[j] += d
		}
		return true
	}
	if !visit(0) {
		return nil
	}
	return best
}

type score struct {
	total           uint64
	errors, lengths []time.Duration
}

func newScore(n int) score {
	return score{errors: make([]time.Duration, n), lengths: make([]time.Duration, n)}
}

// Relax overlap, caps and whole-track restrictions. At a leaf the reachable
// intervals collapse to points and the bound becomes the actual score.
func (s *score) optimistic(sections []SectionResult, lengths, remaining []time.Duration) {
	s.total = 0
	for j, section := range sections {
		target := section.Target
		d := max(lengths[j], min(target, lengths[j]+remaining[j]))
		s.lengths[j] = d
		s.errors[j] = max(target-d, d-target)
		s.total += uint64(s.errors[j])
	}
}

func (s score) better(other score, ranks, best [][]int) bool {
	if s.total != other.total {
		return s.total < other.total
	}
	if cmp := slices.Compare(s.errors, other.errors); cmp != 0 {
		return cmp < 0
	}
	if cmp := slices.Compare(s.lengths, other.lengths); cmp != 0 {
		return cmp < 0
	}
	// Every completion extends these sorted prefixes, so none can compare lower.
	for j, prefix := range ranks {
		if cmp := slices.Compare(prefix, best[j]); cmp != 0 {
			return cmp < 0
		}
	}
	return false
}
