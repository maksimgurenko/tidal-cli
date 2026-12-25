package music

import (
	"slices"
	"strings"
)

type DuplicateGroup struct {
	Value   string
	Entries []Occurrence
	Extra   *int // nil for possible recording matches
}

// FindDuplicates preserves first encounter order, including repeats separated
// by other media. Only exact ID groups identify extra occurrences.
func FindDuplicates(s Snapshot, by string) []DuplicateGroup {
	index := map[string]int{}
	var groups []DuplicateGroup
	for _, e := range s.Entries {
		if e.Resource.Type != Tracks || e.Resource.ID == "" {
			continue
		}
		value := e.Resource.ID
		if by == "isrc" {
			if e.Track == nil || strings.TrimSpace(e.Track.ISRC) == "" {
				continue
			}
			value = e.Track.ISRC
		}
		i, ok := index[value]
		if !ok {
			i = len(groups)
			index[value] = i
			groups = append(groups, DuplicateGroup{Value: value})
		}
		groups[i].Entries = append(groups[i].Entries, e)
	}
	out := []DuplicateGroup{}
	for _, g := range groups {
		if len(g.Entries) < 2 {
			continue
		}
		if by == "isrc" {
			if !slices.ContainsFunc(g.Entries[1:], func(e Occurrence) bool { return e.Resource.ID != g.Entries[0].Resource.ID }) {
				continue
			}
		} else {
			extra := len(g.Entries) - 1
			g.Extra = &extra
		}
		out = append(out, g)
	}
	return out
}
