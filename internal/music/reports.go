package music

import (
	"cmp"
	"math/big"
	"slices"
	"strings"
	"time"
)

// Missing detail still leaves a track occurrence with a linkage ID.
func tracks(s Snapshot) func(func(Occurrence, Track) bool) {
	return func(yield func(Occurrence, Track) bool) {
		for _, e := range s.Entries {
			if e.Resource.Type != Tracks {
				continue
			}
			var t Track
			if e.Track != nil {
				t = *e.Track
			}
			t.ID = TrackID(e.Resource.ID)
			if !yield(e, t) {
				return
			}
		}
	}
}

type Summary struct {
	Duration                             time.Duration
	PartialDuration                      bool
	TrackCount, ArtistCount, RepeatCount int
	OtherCounts                          map[string]int
}

func Summarize(s Snapshot) Summary {
	r := Summary{OtherCounts: map[string]int{}}
	r.Duration, r.PartialDuration = s.Duration()
	for _, e := range s.Entries {
		if e.Resource.Type != Tracks {
			r.OtherCounts[e.Resource.Type]++
		}
	}
	seen := map[TrackID]bool{}
	for _, t := range tracks(s) {
		r.TrackCount++
		if t.ID != "" && seen[t.ID] {
			r.RepeatCount++
		}
		seen[t.ID] = true
	}
	_, artists := ArtistShares(s)
	r.ArtistCount = len(artists)
	return r
}

type ArtistShare struct {
	ArtistCredit
	Count   int
	Percent float64
}

func ArtistShares(s Snapshot) (int, []ArtistShare) {
	n := 0
	shares := []ArtistShare{}
	index := map[ArtistID]int{}
	for _, t := range tracks(s) {
		n++
		seen := map[ArtistID]bool{}
		for _, a := range t.Artists {
			if a.ID == "" || seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			i, ok := index[a.ID]
			if !ok {
				i = len(shares)
				index[a.ID] = i
				shares = append(shares, ArtistShare{ArtistCredit: a})
			}
			if shares[i].Name == "" {
				shares[i].Name = a.Name
			}
			shares[i].Count++
		}
	}
	for i, a := range shares {
		shares[i].Percent = 100 * float64(a.Count) / float64(n)
	}
	return n, shares
}

type TempoPoint struct {
	Position int
	BPM      BPM
}

func TempoPositions(s Snapshot) []TempoPoint {
	points := []TempoPoint{}
	for e, t := range tracks(s) {
		points = append(points, TempoPoint{e.Position, t.BPM})
	}
	return points
}

type TempoStats struct {
	Known, TrackCount      int
	Min, Median, Mean, Max *big.Rat
}

func Tempo(s Snapshot) TempoStats {
	var stats TempoStats
	var values []*big.Rat
	sum := new(big.Rat)
	for _, t := range tracks(s) {
		stats.TrackCount++
		if v := t.BPM.Value(); v != nil {
			values = append(values, v)
			sum.Add(sum, v)
		}
	}
	n := len(values)
	if n == 0 {
		return stats
	}
	slices.SortFunc(values, (*big.Rat).Cmp)
	stats.Known = n
	stats.Min, stats.Max = values[0], values[n-1]
	stats.Mean = sum.Quo(sum, big.NewRat(int64(n), 1))
	mid := new(big.Rat).Add(values[(n-1)/2], values[n/2])
	stats.Median = mid.Quo(mid, big.NewRat(2, 1))
	return stats
}

type ReleaseGroup struct {
	Decade *int
	Count  int
}

func Releases(s Snapshot) []ReleaseGroup {
	groups := []ReleaseGroup{}
	index := map[int]int{}
	for _, t := range tracks(s) {
		year, _, _ := strings.Cut(t.ReleaseDate, "-")
		date, err := time.Parse("2006", year)
		decade := -1
		if err == nil && date.Year() > 0 {
			decade = date.Year() / 10 * 10
		}
		i, ok := index[decade]
		if !ok {
			i = len(groups)
			index[decade] = i
			var g ReleaseGroup
			if decade >= 0 {
				g.Decade = &decade
			}
			groups = append(groups, g)
		}
		groups[i].Count++
	}
	return groups
}

func distinctTracks(s Snapshot) ([]TrackID, map[TrackID]bool) {
	var ids []TrackID
	seen := map[TrackID]bool{}
	for _, t := range tracks(s) {
		if t.ID != "" && !seen[t.ID] {
			ids = append(ids, t.ID)
			seen[t.ID] = true
		}
	}
	return ids, seen
}

type Comparison struct {
	Shared, LeftOnly, RightOnly []TrackID
	Overlap                     *float64
}

func Compare(left, right Snapshot) Comparison {
	r := Comparison{Shared: []TrackID{}, LeftOnly: []TrackID{}, RightOnly: []TrackID{}}
	leftIDs, inLeft := distinctTracks(left)
	rightIDs, inRight := distinctTracks(right)
	for _, id := range leftIDs {
		if inRight[id] {
			r.Shared = append(r.Shared, id)
		} else {
			r.LeftOnly = append(r.LeftOnly, id)
		}
	}
	for _, id := range rightIDs {
		if !inLeft[id] {
			r.RightOnly = append(r.RightOnly, id)
		}
	}
	if union := len(leftIDs) + len(r.RightOnly); union != 0 {
		ratio := float64(len(r.Shared)) / float64(union)
		r.Overlap = &ratio
	}
	return r
}

type ReusedTrack struct {
	ID          TrackID
	PlaylistIDs []PlaylistID
}

func Reuse(lists []Snapshot) []ReusedTrack {
	result := []ReusedTrack{}
	seen := map[PlaylistID]bool{}
	index := map[TrackID]int{}
	for _, s := range lists {
		if seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		ids, _ := distinctTracks(s)
		for _, id := range ids {
			i, ok := index[id]
			if !ok {
				i = len(result)
				index[id] = i
				result = append(result, ReusedTrack{ID: id})
			}
			result[i].PlaylistIDs = append(result[i].PlaylistIDs, s.ID)
		}
	}
	slices.SortStableFunc(result, func(a, b ReusedTrack) int { return cmp.Compare(len(b.PlaylistIDs), len(a.PlaylistIDs)) })
	return result
}

type CoverageEntry struct {
	Position int
	ItemID   ItemID
	Missing  []string
}

// Coverage counts fields using the caller's public track field mapping.
func Coverage(s Snapshot, fields []string, present func(Track) map[string]bool) (map[string]int, []CoverageEntry) {
	known := map[string]int{}
	for _, name := range fields {
		known[name] = 0
	}
	entries := []CoverageEntry{}
	for e, t := range tracks(s) {
		row := CoverageEntry{e.Position, e.ItemID, []string{}}
		has := present(t)
		for _, name := range fields {
			if has[name] {
				known[name]++
			} else {
				row.Missing = append(row.Missing, name)
			}
		}
		entries = append(entries, row)
	}
	return known, entries
}
