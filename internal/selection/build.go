package selection

import (
	"errors"
	"slices"
	"time"

	"tidal-cli/internal/music"
)

// SourceIndex and Position are one-based. Zero and empty IDs mean absent.
type Origin struct {
	SourceIndex, Position int
	EntryID               music.ItemID
	Seed                  music.TrackID
}

type Candidate struct {
	Origins []Origin
	Track   music.Track
	Rank    int
}

type Section struct {
	Label          string
	Target         time.Duration
	MinBPM, MaxBPM music.BPM
}

type Rules struct {
	Sections            []Section
	KeepDuplicates      bool
	ExcludedIDs         map[music.TrackID]bool
	ExcludedArtists     map[music.ArtistID]bool
	Key, Scale          string
	MinYear, MaxYear    int
	MaxPopularity       music.Popularity
	Clean               bool
	Order               string
	Count, MaxPerArtist int
	SpaceArtists        bool
}

type SectionResult struct {
	Section
	Excluded              Exclusions
	PartialDuration       bool
	Selected              []Candidate
	Achieved, Gap, Excess time.Duration
}

type Selection struct {
	Sections []SectionResult
	Adjacent []AdjacentPair
	States   int
}

const stateLimit = 1_000_000

type AdjacentPair struct {
	Left      int              `json:"left"`
	Right     int              `json:"right"`
	ArtistIDs []music.ArtistID `json:"artistIds"`
}

var ErrLimit = errors.New("SELECTION_LIMIT: narrow sources or reduce constraints")

type budget struct{ used, limit int }

func (b *budget) visit() bool {
	if b.used == b.limit {
		return false
	}
	b.used++
	return true
}

// Build returns a proven selection or no result. Zero count and artist limits
// mean unrestricted. Original candidate ranks and origins survive sorting.
func Build(candidates []Candidate, rules Rules) (Selection, error) {
	return build(candidates, rules, stateLimit)
}

func build(input []Candidate, r Rules, limit int) (Selection, error) {
	pool, sections, err := prepare(input, r)
	if err != nil {
		return Selection{}, err
	}
	if r.Count < 0 || r.MaxPerArtist < 0 || r.Count > 0 && sections[0].Target != 0 {
		return Selection{}, errors.New("invalid selection limits")
	}
	if !durationsFit(pool, sections) {
		return Selection{}, errors.New("selection duration overflow")
	}

	credits := make([][]music.ArtistID, len(pool))
	for i, c := range pool {
		for _, a := range c.Track.Artists {
			if !slices.Contains(credits[i], a.ID) {
				credits[i] = append(credits[i], a.ID)
			}
		}
	}
	b := budget{limit: limit}
	ranks := allocate(pool, sections, r, credits, &b)
	if ranks == nil {
		return Selection{}, ErrLimit
	}
	if r.SpaceArtists && r.Order == "" && !space(ranks, credits, &b) {
		return Selection{}, ErrLimit
	}

	result := Selection{Sections: sections, States: b.used, Adjacent: []AdjacentPair{}}
	assigned := make([]bool, len(pool))
	counts := artistCounts{}
	previous, pos := -1, 0
	for j, ids := range ranks {
		s := &sections[j]
		for _, i := range ids {
			assigned[i] = true
			counts.add(credits[i], 1)
			if previous >= 0 {
				var shared []music.ArtistID
				for _, id := range credits[previous] {
					if id != "" && slices.Contains(credits[i], id) {
						shared = append(shared, id)
					}
				}
				if len(shared) > 0 {
					result.Adjacent = append(result.Adjacent, AdjacentPair{pos, pos + 1, shared})
				}
			}
			previous = i
			pos++
			s.Selected = append(s.Selected, pool[i].Candidate)
			if d := pool[i].Track.Duration; d != nil {
				s.Achieved += *d
			} else {
				s.PartialDuration = true
			}
		}
		if s.Target != 0 {
			s.Gap = max(0, s.Target-s.Achieved)
			s.Excess = max(0, s.Achieved-s.Target)
		}
	}
	for i, c := range pool {
		if !assigned[i] && counts.blocked(credits[i], r.MaxPerArtist) {
			for _, j := range c.options {
				sections[j].Excluded.MaxPerArtist++
			}
		}
	}
	return result, nil
}

// Bound the two sums separately. Their combined absolute error fits uint64.
func durationsFit(pool []eligible, sections []SectionResult) bool {
	var available, requested time.Duration
	for _, c := range pool {
		if d := c.Track.Duration; d != nil {
			available += *d
			if available < 0 {
				return false
			}
		}
	}
	for _, s := range sections {
		requested += s.Target
		if requested < 0 {
			return false
		}
	}
	return true
}

type artistCounts map[music.ArtistID]int

func (a artistCounts) add(ids []music.ArtistID, delta int) {
	for _, id := range ids {
		a[id] += delta
	}
}

func (a artistCounts) blocked(ids []music.ArtistID, limit int) bool {
	if limit == 0 {
		return false
	}
	if len(ids) == 0 {
		return true
	}
	for _, id := range ids {
		if id == "" || a[id] >= limit {
			return true
		}
	}
	return false
}
