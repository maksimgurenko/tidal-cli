package selection

import (
	"errors"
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
	Sections         []Section
	KeepDuplicates   bool
	ExcludedIDs      map[music.TrackID]bool
	ExcludedArtists  map[music.ArtistID]bool
	Key, Scale       string
	MinYear, MaxYear int
	MaxPopularity    music.Popularity
	Clean            bool
	Order            string
}

type SectionResult struct {
	Section
	Excluded        Exclusions
	PartialDuration bool
	Selected        []Candidate
	Achieved, Gap   time.Duration
}

type Selection struct {
	Sections []SectionResult
	States   int
}

const stateLimit = 1_000_000

var (
	ErrLimit      = errors.New("SELECTION_LIMIT: narrow sources or reduce constraints")
	ErrNoExactFit = errors.New("selection requires an exact fit")
)

// Build selects all eligible untimed candidates. Timed allocation currently
// returns only exact fits and never estimates a shortfall.
func Build(candidates []Candidate, rules Rules) (Selection, error) {
	ranked, sections, err := prepare(candidates, rules)
	if err != nil {
		return Selection{}, err
	}
	result := Selection{Sections: sections}
	if sections[0].Target == 0 {
		s := &sections[0]
		for _, c := range ranked {
			s.Selected = append(s.Selected, c.Candidate)
			if d := c.Track.Duration; d != nil {
				s.Achieved += *d
			} else {
				s.PartialDuration = true
			}
		}
		return result, nil
	}
	var visit func(int) error
	visit = func(i int) error {
		if result.States == stateLimit {
			return ErrLimit
		}
		result.States++
		if i == len(ranked) {
			for _, s := range result.Sections {
				if s.Gap != 0 {
					return ErrNoExactFit
				}
			}
			return nil
		}

		c := ranked[i]
		length := *c.Track.Duration
		for _, j := range c.options {
			s := &result.Sections[j]
			if length > s.Gap {
				continue // Positive lengths can never undo an overshoot.
			}
			s.Selected = append(s.Selected, c.Candidate)
			s.Gap -= length
			s.Achieved += length
			if err := visit(i + 1); err != ErrNoExactFit {
				return err
			}
			s.Selected = s.Selected[:len(s.Selected)-1]
			s.Gap += length
			s.Achieved -= length
		}
		return visit(i + 1) // Omit only after trying every eligible section.
	}
	if err := visit(0); err != nil {
		return Selection{}, err
	}
	return result, nil
}
