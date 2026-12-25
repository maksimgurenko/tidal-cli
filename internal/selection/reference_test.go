package selection

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"tidal-cli/internal/music"
)

func TestExhaustiveSelection(t *testing.T) {
	for n := 0; n <= 8; n++ {
		for seed := range 96 {
			t.Run(fmt.Sprintf("n%d/seed%d", n, seed), func(t *testing.T) {
				rng := rand.New(rand.NewPCG(uint64(n), uint64(seed)))
				pool := fixture(make([]music.BPM, n)...)
				for i := range pool {
					c := &pool[i]
					c.Origins = []Origin{{SourceIndex: 1, Position: i + 1}}
					if i > 0 && rng.IntN(4) == 0 {
						c.Track = pool[rng.IntN(i)].Track
						continue
					}
					c.Track.BPM = []music.BPM{"90", "100", "105", "110", "115"}[rng.IntN(5)]
					*c.Track.Duration = time.Duration(rng.IntN(5)) * time.Minute
					explicit := rng.IntN(5) == 0
					c.Track.Explicit = &explicit
					for range 1 + rng.IntN(2) {
						c.Track.Artists = append(c.Track.Artists, music.ArtistCredit{ID: music.ArtistID(strconv.Itoa(rng.IntN(4)))})
					}
				}
				r := Rules{KeepDuplicates: seed%2 == 0, Clean: seed%4 < 2, MaxPerArtist: rng.IntN(3), SpaceArtists: seed%7 != 0}
				if seed%5 < 2 {
					r.Order = "duration:desc"
				}
				if seed%6 < 2 {
					r.Sections = []Section{{}}
					r.Count = rng.IntN(n + 1)
				} else {
					r.Sections = []Section{{"a", 4 * time.Minute, "100", "115"}, {"b", 3 * time.Minute, "90", "105"}, {"c", 2 * time.Minute, "100", "110"}}
				}
				want := exhaustive(pool, r)
				slices.Reverse(pool) // Rank, not slice position, defines source order.
				got, err := Build(pool, r)
				got.States = 0
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("rules %+v\ngot %+v, %v\nwant %+v", r, got, err, want)
				}
			})
		}
	}
}

// The reference works only on these known, streamable integer-BPM fixtures.
// Filter independently, enumerate every assignment including omission, then
// enumerate all within-section permutations of the winning membership.
func exhaustive(input []Candidate, r Rules) Selection {
	out := Selection{Sections: make([]SectionResult, len(r.Sections)), Adjacent: []AdjacentPair{}}
	for j, s := range r.Sections {
		out.Sections[j].Section = s
	}
	pool := slices.Clone(input)
	first := map[music.TrackID]int{}
	duplicate := map[int]bool{}
	for i, c := range pool {
		if k, seen := first[c.Track.ID]; seen && !r.KeepDuplicates {
			duplicate[i] = true
			pool[k].Origins = append(slices.Clone(pool[k].Origins), c.Origins...)
		} else {
			first[c.Track.ID] = i
		}
	}
	if r.Order != "" {
		slices.SortStableFunc(pool, func(a, b Candidate) int { return cmp.Compare(*b.Track.Duration, *a.Track.Duration) })
	}
	options := make([][]int, len(pool))
	for i, c := range pool {
		options[i] = []int{-1}
		bpm, _ := strconv.Atoi(string(c.Track.BPM))
		for j, s := range r.Sections {
			e := &out.Sections[j].Excluded
			before := *e
			if duplicate[c.Rank] {
				e.Duplicate++
			}
			if r.Clean && *c.Track.Explicit {
				e.Clean++
			}
			lo, _ := strconv.Atoi(string(s.MinBPM))
			hi, _ := strconv.Atoi(string(s.MaxBPM))
			if s.MinBPM != "" && (bpm < lo || bpm > hi) {
				e.OutsideBPM++
			}
			if before == *e {
				options[i] = append(options[i], j)
			}
		}
	}
	// Count each credited artist once per occurrence, even on duplicate credits.
	valid := func(members []int) bool {
		if r.MaxPerArtist == 0 {
			return true
		}
		counts := map[music.ArtistID]int{}
		for _, i := range members {
			seen := map[music.ArtistID]bool{}
			for _, a := range pool[i].Track.Artists {
				if !seen[a.ID] {
					seen[a.ID] = true
					counts[a.ID]++
					if counts[a.ID] > r.MaxPerArtist {
						return false
					}
				}
			}
		}
		return true
	}
	best := enumerateMembership(pool, r, options, valid)
	var order []int
	for j := range r.Sections {
		for i, section := range best {
			if section == j {
				order = append(order, i)
			}
		}
	}
	for i, section := range best {
		if section < 0 && !valid(append(slices.Clone(order), i)) {
			for _, j := range options[i][1:] {
				out.Sections[j].Excluded.MaxPerArtist++
			}
		}
	}
	winner, pairs := enumerateSpacing(pool, order, best, r.SpaceArtists && r.Order == "")
	out.Adjacent = pairs
	for _, i := range winner {
		s := &out.Sections[best[i]]
		s.Selected = append(s.Selected, pool[i])
		s.Achieved += *pool[i].Track.Duration
	}
	for j := range out.Sections {
		s := &out.Sections[j]
		if s.Target > 0 {
			s.Gap = max(0, s.Target-s.Achieved)
			s.Excess = max(0, s.Achieved-s.Target)
		}
	}
	return out
}

func enumerateMembership(pool []Candidate, r Rules, options [][]int, valid func([]int) bool) []int {
	assignments := 1
	for _, choices := range options {
		assignments *= len(choices)
	}
	var bestKey, best []int
	slots := make([]int, len(pool))
	for code := range assignments {
		var members []int
		for i, choices := range options {
			slots[i] = choices[code%len(choices)]
			code /= len(choices)
			if slots[i] >= 0 {
				members = append(members, i)
			}
		}
		if r.Count > 0 && len(members) > r.Count || !valid(members) {
			continue
		}
		// A single lexicographic key. -1 ends each list before any rank.
		key := make([]int, 1+2*len(r.Sections))
		for j, s := range r.Sections {
			var sum time.Duration
			for _, i := range members {
				if slots[i] == j {
					sum += *pool[i].Track.Duration
					key = append(key, i)
				}
			}
			key = append(key, -1)
			if s.Target == 0 {
				key[0] = -len(members)
				continue
			}
			delta := int((sum - s.Target) / time.Second)
			if delta < 0 {
				delta = -delta
			}
			key[0] += delta
			key[j+1] = delta
			key[j+1+len(r.Sections)] = int(sum / time.Second)
		}
		if bestKey == nil || slices.Compare(key, bestKey) < 0 {
			bestKey, best = key, slices.Clone(slots)
		}
	}
	return best
}

func enumerateSpacing(pool []Candidate, order, best []int, allow bool) ([]int, []AdjacentPair) {
	pairs := func(order []int) []AdjacentPair {
		result := []AdjacentPair{}
		for k := 1; k < len(order); k++ {
			var shared []music.ArtistID
			for _, a := range pool[order[k-1]].Track.Artists {
				for _, b := range pool[order[k]].Track.Artists {
					if a.ID == b.ID && !slices.Contains(shared, a.ID) {
						shared = append(shared, a.ID)
					}
				}
			}
			if len(shared) > 0 {
				result = append(result, AdjacentPair{k, k + 1, shared})
			}
		}
		return result
	}
	winner := slices.Clone(order)
	adjacent := pairs(order)
	var permute func(int)
	permute = func(k int) {
		if k == len(order) {
			p := pairs(order)
			if len(p) < len(adjacent) || len(p) == len(adjacent) && slices.Compare(order, winner) < 0 {
				adjacent, winner = p, slices.Clone(order)
			}
			return
		}
		for i := k; i < len(order) && best[order[i]] == best[order[k]]; i++ {
			order[k], order[i] = order[i], order[k]
			permute(k + 1)
			order[k], order[i] = order[i], order[k]
		}
	}
	if allow {
		permute(0)
	}
	return winner, adjacent
}
