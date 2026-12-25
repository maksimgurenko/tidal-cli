package selection

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"tidal-cli/internal/music"
)

type Candidate struct {
	Track music.Track
	Rank  int
}

type Section struct {
	Label          string
	Target         time.Duration
	MinBPM, MaxBPM music.BPM
}

type Rules struct {
	Sections []Section
}

type SectionResult struct {
	Section
	Selected      []Candidate
	Achieved, Gap time.Duration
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

// Build currently accepts distinct, complete, eligible tracks and timed
// sections. It returns only exact fits and never estimates a shortfall.
func Build(candidates []Candidate, rules Rules) (Selection, error) {
	if len(rules.Sections) == 0 {
		return Selection{}, errors.New("missing sections")
	}
	ranked := slices.Clone(candidates)
	slices.SortStableFunc(ranked, func(a, b Candidate) int { return cmp.Compare(a.Rank, b.Rank) })
	seen := make(map[music.TrackID]bool)
	for _, c := range ranked {
		t := c.Track
		if t.ID == "" || seen[t.ID] || t.Duration == nil || *t.Duration <= 0 || t.Availability != music.Available || t.BPM.Value() == nil {
			return Selection{}, errors.New("expected distinct complete eligible tracks")
		}
		seen[t.ID] = true
	}

	result := Selection{Sections: make([]SectionResult, len(rules.Sections))}
	options := make([][]int, len(ranked))
	for j, s := range rules.Sections {
		lo, hi := s.MinBPM.Value(), s.MaxBPM.Value()
		if s.Target <= 0 || lo == nil || hi == nil || lo.Cmp(hi) > 0 {
			return Selection{}, errors.New("invalid timed section")
		}
		result.Sections[j] = SectionResult{Section: s, Gap: s.Target}
		for i, c := range ranked {
			bpm := c.Track.BPM.Value()
			if bpm.Cmp(lo) >= 0 && bpm.Cmp(hi) <= 0 {
				options[i] = append(options[i], j)
			}
		}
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
		for _, j := range options[i] {
			s := &result.Sections[j]
			if length > s.Gap {
				continue // Positive lengths can never undo an overshoot.
			}
			s.Selected = append(s.Selected, c)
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
