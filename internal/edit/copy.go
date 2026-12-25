package edit

import (
	"fmt"
	"slices"

	"tidal-cli/internal/music"
)

// CopyEntries selects original positions before filtering non-track media.
func CopyEntries(s music.Snapshot, positions []int) ([]music.Occurrence, error) {
	ordered := slices.Sorted(slices.Values(positions))
	var entries []music.Occurrence
	for i, pos := range ordered {
		if pos < 1 || pos > len(s.Entries) {
			return nil, fmt.Errorf("position %d outside playlist of size %d", pos, len(s.Entries))
		}
		if i > 0 && ordered[i-1] == pos {
			return nil, fmt.Errorf("repeated position %d", pos)
		}
		entries = append(entries, s.Entries[pos-1])
	}
	return entries, nil
}

// Copy inserts exact IDs. Only explicit source limitations exclude tracks here.
// Review must independently check regional eligibility for every surviving ID.
func Copy(entries []music.Occurrence, faithful bool, insert func([]music.Track) (PlanResult, error)) (PlanResult, error) {
	var tracks []music.Track
	var inputs []int
	var skips []Skip
	for i, e := range entries {
		var reason string
		switch {
		case e.Resource.Type != music.Tracks:
			reason = "not a track"
		case e.AccessLimitation != "":
			reason = "access limited: " + e.AccessLimitation
		case e.Track != nil && e.Track.Availability == music.Unavailable:
			reason = "unavailable"
		default:
			tracks = append(tracks, music.Track{ID: music.TrackID(e.Resource.ID)})
			inputs = append(inputs, i+1)
			continue
		}
		reason = fmt.Sprintf("playlist %q position %d (%s %q) %s", e.PlaylistID, e.Position, e.Resource.Type, e.Resource.ID, reason)
		if faithful {
			return PlanResult{}, fmt.Errorf("cannot duplicate %s", reason)
		}
		skips = append(skips, Skip{Input: i + 1, Entry: e, Reason: reason})
	}
	p, err := insert(tracks)
	if err != nil {
		return PlanResult{}, err
	}
	// Duplicate skips are numbered within the track-only batch. Restore
	// original input numbers for preview and exact eligibility diagnostics.
	for _, s := range p.Skips {
		s.Input = inputs[s.Input-1]
		s.Entry = entries[s.Input-1]
		skips = append(skips, s)
	}
	slices.SortFunc(skips, func(a, b Skip) int { return a.Input - b.Input })
	p.Skips = skips
	p.Selected = entries
	return p, nil
}
