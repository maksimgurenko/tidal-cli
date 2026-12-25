package cli

import (
	"context"
	"errors"
	"strconv"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

func occurrenceRow(e music.Occurrence) Row {
	return Row{"id": known(e.Resource.ID), "position": e.Position, "entryId": known(e.ItemID)}
}

func duplicateReport(s music.Snapshot, by string) Result {
	if by == "" {
		by = "id"
	}
	groups := []Row{}
	for _, g := range music.FindDuplicates(s, by) {
		entries := make([]Row, len(g.Entries))
		for i, e := range g.Entries {
			entries[i] = occurrenceRow(e)
		}
		groups = append(groups, Row{"value": g.Value, "entries": entries, "extra": g.Extra})
	}
	return Result{Kind: "duplicates", Data: []Row{{"playlistId": s.ID, "by": by, "groups": groups}}}
}

func availabilityReport(s music.Snapshot) Result {
	entries := []Row{}
	for _, e := range s.Entries {
		if e.Resource.Type != music.Tracks {
			continue
		}
		row := occurrenceRow(e)
		row["availability"] = nil
		if e.Track != nil {
			row["availability"] = availabilityValue(e.Track.Availability)
		}
		entries = append(entries, row)
	}
	return Result{Kind: "availability", Data: []Row{{"playlistId": s.ID, "entries": entries}}}
}

func alternativesReport(e music.Occurrence, original music.Track, candidates []music.Track, reason string) Result {
	var rows []Row
	if candidates != nil {
		rows = make([]Row, len(candidates))
		for i, t := range candidates {
			rows[i] = TrackRow(t)
		}
	}
	return Result{Kind: "alternatives", Columns: []string{"playlistId", "position", "entryId", "original", "candidates", "reason"}, Data: []Row{{
		"playlistId": e.PlaylistID, "position": e.Position, "entryId": known(e.ItemID), "original": TrackRow(original), "candidates": rows, "reason": known(reason),
	}}}
}

func Maintenance(ctx context.Context, in Input, a *Analysis) (Result, error) {
	s, err := a.Snapshot(ctx, in.Args[0])
	if err != nil {
		return Result{}, err
	}
	switch in.Path {
	case "analyze duplicates":
		return duplicateReport(s, in.Value("by")), nil
	case "analyze availability":
		return availabilityReport(s), nil
	default:
		pos, _ := strconv.Atoi(in.Value("position"))
		if pos < 1 || pos > len(s.Entries) || s.Entries[pos-1].Resource.Type != music.Tracks {
			if len(a.Issues) > 0 {
				return Result{Kind: "alternatives"}, nil
			}
			return Result{}, Fail(4, "POSITION", "No track at that playlist position.")
		}
		e := s.Entries[pos-1]
		original := music.Track{ID: music.TrackID(e.Resource.ID)}
		if e.Track != nil {
			original = *e.Track
		}
		if len(a.Issues) > 0 {
			return alternativesReport(e, original, nil, "Alternatives unknown. Playlist traversal stopped early."), nil
		}
		candidates, reason, err := library.Alternatives(ctx, a.App, original)
		if errors.Is(err, context.Canceled) {
			return Result{}, err
		}
		if err != nil {
			a.incomplete("track:"+string(original.ID), reason, err)
		} else if reason != "" {
			a.Note = reason
		}
		return alternativesReport(e, original, candidates, reason), nil
	}
}
