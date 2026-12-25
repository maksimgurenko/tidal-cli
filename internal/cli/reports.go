package cli

import (
	"context"
	"math/big"
	"slices"
	"strings"

	"tidal-cli/internal/music"
)

// TrackRow contains typed nil slices and pointers. A known empty list,
// explicit=false and a measured zero are all present.
func fieldPresence(t music.Track) map[string]bool {
	presence := map[string]bool{}
	for field, value := range TrackRow(t) {
		switch v := value.(type) {
		case []any:
			presence[field] = v != nil && !slices.Contains(v, nil)
		case []string:
			presence[field] = v != nil
		case []music.TrackID:
			presence[field] = v != nil
		case *bool:
			presence[field] = v != nil
		default:
			presence[field] = v != nil
		}
	}
	return presence
}

func statistic(v *big.Rat) any {
	if v == nil {
		return nil
	}
	n, _ := v.Float64()
	return n
}

func Reports(ctx context.Context, in Input, a *Analysis) (Result, error) {
	kind := strings.TrimPrefix(in.Path, "analyze ")
	lists := make([]music.Snapshot, 0, len(in.Args))
	for _, arg := range in.Args {
		if a.Diagnostic != nil {
			a.Issues = append(a.Issues, Issue{Input: arg, Reason: "Playlist skipped after rate limit."})
			continue
		}
		s, err := a.Snapshot(ctx, arg)
		if err != nil {
			return Result{}, err
		}
		lists = append(lists, s)
	}
	s := lists[0]
	row := Row{"playlistId": s.ID}
	switch kind {
	case "summary":
		r := music.Summarize(s)
		row["duration"], row["partialDuration"] = r.Duration.Seconds(), r.PartialDuration || len(a.Issues) > 0
		row["trackCount"], row["artistCount"], row["repeatCount"], row["otherCounts"] = r.TrackCount, r.ArtistCount, r.RepeatCount, r.OtherCounts
	case "tempo":
		if in.Has("by-position") {
			positions := []Row{}
			for _, p := range music.TempoPositions(s) {
				positions = append(positions, Row{"position": p.Position, "bpm": number(string(p.BPM))})
			}
			row["positions"] = positions
		} else {
			r := music.Tempo(s)
			row["known"], row["trackCount"] = r.Known, r.TrackCount
			row["min"], row["median"], row["mean"], row["max"] = statistic(r.Min), statistic(r.Median), statistic(r.Mean), statistic(r.Max)
		}
	case "artists":
		n, shares := music.ArtistShares(s)
		artists := []Row{}
		for _, a := range shares {
			artists = append(artists, Row{"id": a.ID, "name": known(a.Name), "count": a.Count, "percent": a.Percent})
		}
		row["trackCount"], row["artists"] = n, artists
	case "releases":
		decades := []Row{}
		for _, g := range music.Releases(s) {
			decades = append(decades, Row{"decade": g.Decade, "count": g.Count})
		}
		row["decades"] = decades
	case "compare":
		if len(lists) < 2 {
			return Result{Kind: kind}, nil
		}
		r := music.Compare(s, lists[1])
		row = Row{"leftId": s.ID, "rightId": lists[1].ID, "shared": r.Shared, "leftOnly": r.LeftOnly, "rightOnly": r.RightOnly, "overlap": r.Overlap}
	case "reuse":
		ids := []music.PlaylistID{}
		for _, source := range lists {
			ids = append(ids, source.ID)
		}
		tracks := []Row{}
		for _, t := range music.Reuse(lists) {
			tracks = append(tracks, Row{"id": t.ID, "playlistIds": t.PlaylistIDs, "count": len(t.PlaylistIDs)})
		}
		row = Row{"playlistIds": ids, "tracks": tracks}
	case "coverage":
		counts, entries := music.Coverage(s, strings.Split(in.Value("fields"), ","), fieldPresence)
		rows := []Row{}
		for _, e := range entries {
			rows = append(rows, Row{"position": e.Position, "entryId": known(e.ItemID), "missing": e.Missing})
		}
		row["trackCount"], row["known"], row["entries"] = len(rows), counts, rows
	}
	return Result{Kind: kind, Data: []Row{row}}, nil
}
