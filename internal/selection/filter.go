package selection

import (
	"cmp"
	"errors"
	"math/big"
	"slices"
	"time"

	"tidal-cli/internal/music"
)

type Exclusions struct {
	Duplicate           int `json:"duplicate"`
	ExcludedSource      int `json:"excludedSource"`
	Unavailable         int `json:"unavailable"`
	UnknownAvailability int `json:"unknownAvailability"`
	UnknownDuration     int `json:"unknownDuration"`
	UnknownBPM          int `json:"unknownBpm"`
	OutsideBPM          int `json:"outsideBpm"`
	Key                 int `json:"key"`
	Scale               int `json:"scale"`
	Year                int `json:"year"`
	MaxPopularity       int `json:"maxPopularity"`
	Clean               int `json:"clean"`
	ExcludeArtist       int `json:"excludeArtist"`
	MaxPerArtist        int `json:"maxPerArtist"`
}

type eligible struct {
	Candidate
	options []int // section indexes in request order
}

type tempoRange struct{ lo, hi *big.Rat }

// prepare returns eligible occurrences in allocation rank order. Count
// every failed test on every input, including copies dropped by skip.
func prepare(input []Candidate, r Rules) ([]eligible, []SectionResult, error) {
	if len(r.Sections) == 0 {
		return nil, nil, errors.New("missing sections")
	}
	if r.MinYear < 0 || r.MinYear > r.MaxYear || r.MinYear == 0 && r.MaxYear != 0 {
		return nil, nil, errors.New("invalid year range")
	}
	ceiling := r.MaxPopularity.Value()
	if r.MaxPopularity != "" && ceiling == nil {
		return nil, nil, errors.New("invalid popularity limit")
	}
	sections := make([]SectionResult, len(r.Sections))
	bounds := make([]tempoRange, len(sections))
	for j, s := range r.Sections {
		if s.Target < 0 || s.Target == 0 && len(sections) > 1 {
			return nil, nil, errors.New("invalid section target")
		}
		if s.MinBPM != "" || s.MaxBPM != "" {
			lo, hi := s.MinBPM.Value(), s.MaxBPM.Value()
			if lo == nil || hi == nil || lo.Cmp(hi) > 0 {
				return nil, nil, errors.New("invalid bpm range")
			}
			bounds[j] = tempoRange{lo, hi}
		}
		sections[j] = SectionResult{Section: s, Gap: s.Target}
	}

	pool := slices.Clone(input)
	slices.SortStableFunc(pool, func(a, b Candidate) int { return cmp.Compare(a.Rank, b.Rank) })
	first := make(map[music.TrackID]int)
	for i, c := range pool {
		t := c.Track
		if t.ID == "" {
			return nil, nil, errors.New("missing track ID")
		}
		if t.Duration != nil && *t.Duration < 0 {
			return nil, nil, errors.New("negative track duration")
		}
		if index, seen := first[t.ID]; seen && !r.KeepDuplicates {
			pool[index].Origins = append(pool[index].Origins, c.Origins...)
		} else {
			first[t.ID] = i
			pool[i].Origins = slices.Clone(c.Origins)
		}
	}
	var ranked []eligible
	for i, c := range pool {
		t := c.Track
		duplicate := !r.KeepDuplicates && first[t.ID] != i
		bpm := t.BPM.Value()
		var options []int
		for j := range sections {
			s := &sections[j]
			if s.Excluded.check(t, r, duplicate, s.Target > 0, bounds[j], bpm, ceiling) {
				options = append(options, j)
			}
		}
		if len(options) > 0 {
			ranked = append(ranked, eligible{c, options})
		}
	}
	if r.Order != "" {
		compare, err := music.TrackComparator(r.Order)
		if err != nil {
			return nil, nil, err
		}
		slices.SortStableFunc(ranked, func(a, b eligible) int { return compare(a.Track, b.Track) })
	}
	return ranked, sections, nil
}

func (e *Exclusions) check(t music.Track, r Rules, duplicate, timed bool, bounds tempoRange, bpm, ceiling *big.Rat) bool {
	before := *e
	if duplicate {
		e.Duplicate++
	}
	if r.ExcludedIDs[t.ID] {
		e.ExcludedSource++
	}
	switch t.Availability {
	case music.Available:
	case music.Unavailable:
		e.Unavailable++
	default:
		e.UnknownAvailability++
	}
	if timed && t.Duration == nil {
		e.UnknownDuration++
	}
	if bounds.lo != nil {
		if bpm == nil {
			e.UnknownBPM++
		} else if bpm.Cmp(bounds.lo) < 0 || bpm.Cmp(bounds.hi) > 0 {
			e.OutsideBPM++
		}
	}
	if r.Key != "" && r.Key != t.Key {
		e.Key++
	}
	if r.Scale != "" && r.Scale != t.Scale {
		e.Scale++
	}
	if r.MinYear != 0 {
		year := releaseYear(t.ReleaseDate)
		if year < r.MinYear || year > r.MaxYear {
			e.Year++
		}
	}
	if ceiling != nil {
		if score := t.Popularity.Value(); score == nil || score.Cmp(ceiling) > 0 {
			e.MaxPopularity++
		}
	}
	if r.Clean && (t.Explicit == nil || *t.Explicit) {
		e.Clean++
	}
	if len(r.ExcludedArtists) > 0 && (len(t.Artists) == 0 || slices.ContainsFunc(t.Artists, func(a music.ArtistCredit) bool {
		return a.ID == "" || r.ExcludedArtists[a.ID]
	})) {
		e.ExcludeArtist++
	}
	return *e == before
}

func releaseYear(date string) int {
	for _, layout := range []string{time.DateOnly, "2006-01", "2006"} {
		if d, err := time.Parse(layout, date); err == nil {
			return d.Year()
		}
	}
	return 0
}
