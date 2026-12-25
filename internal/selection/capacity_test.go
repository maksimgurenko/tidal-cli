package selection

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"
	"time"

	"tidal-cli/internal/music"
)

// Plant a feasible 600/2400/600 answer, so even when proof is expensive
// we know any nonzero shortage would be false. Vary its position in the pool.
func capacityPool(n int, shuffle bool) []Candidate {
	rng := rand.New(rand.NewPCG(20, uint64(n)))
	pool := fixture(make([]music.BPM, n)...)
	for i, c := range pool {
		track := &pool[i].Track
		track.BPM = []music.BPM{"95", "103", "110", "130", "138", "145"}[rng.IntN(6)]
		seconds := 170 + rng.IntN(130)
		explicit := rng.IntN(5) == 0
		artist := rng.IntN(30)
		if i < 18 {
			track.BPM = "138"
			if i < 3 {
				track.BPM = "110"
			} else if i >= 15 {
				track.BPM = "95"
			}
			seconds = []int{170, 200, 230}[i%3]
			explicit = false
			artist = i / 2
		}
		*c.Track.Duration = time.Duration(seconds) * time.Second
		track.Explicit = &explicit
		track.Artists = []music.ArtistCredit{{ID: music.ArtistID(strconv.Itoa(artist))}}
		if i%4 == 0 {
			track.Artists = append(track.Artists, music.ArtistCredit{ID: music.ArtistID(fmt.Sprintf("guest%d", i%12))})
		}
	}
	if shuffle {
		rng.Shuffle(n, func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
		for i := range pool {
			pool[i].Rank = i
		}
	}
	return pool
}

func TestSelectionCapacity(t *testing.T) {
	gym := workout()
	gym.Clean, gym.MaxPerArtist = true, 2
	g03 := fixture("110", "115", "138", "138", "138", "138", "138", "138", "138", "138", "90", "95")
	for i := range g03 {
		g03[i].Track.Artists = []music.ArtistCredit{{ID: music.ArtistID(strconv.Itoa(i / 2))}}
		g03[i].Track.Explicit = new(bool)
	}
	g14 := fixture("138", "138", "138", "138", "138", "138", "138", "138", "138", "", "150")
	for _, c := range g14 {
		*c.Track.Duration = 4 * time.Minute
	}

	measure := func(t *testing.T, pool []Candidate, r Rules, wantGap time.Duration, allowLimit bool) {
		eligible := make([]int, len(r.Sections))
		for j, s := range r.Sections {
			for _, c := range pool {
				bpm := c.Track.BPM.Value()
				if bpm != nil && bpm.Cmp(s.MinBPM.Value()) >= 0 && bpm.Cmp(s.MaxBPM.Value()) <= 0 && (!r.Clean || !*c.Track.Explicit) {
					eligible[j]++
				}
			}
		}
		start := time.Now()
		got, err := Build(pool, r)
		elapsed := time.Since(start)
		states := got.States
		if err == ErrLimit {
			states = stateLimit
		}
		t.Logf("n=%d eligible=%v states=%d elapsed=%v error=%v", len(pool), eligible, states, elapsed, err)
		if allowLimit && err == ErrLimit && reflect.DeepEqual(got, Selection{}) {
			return
		}
		if err != nil || len(got.Sections) != len(r.Sections) || got.States > 1_000_000 {
			t.Fatal(got, err)
		}
		used := map[int]bool{}
		counts := map[music.ArtistID]int{}
		for j, s := range got.Sections {
			var duration time.Duration
			for _, c := range s.Selected {
				bpm := c.Track.BPM.Value()
				if used[c.Rank] || !reflect.DeepEqual(c, pool[c.Rank]) || bpm == nil || bpm.Cmp(s.MinBPM.Value()) < 0 || bpm.Cmp(s.MaxBPM.Value()) > 0 || r.Clean && *c.Track.Explicit {
					t.Fatalf("invalid occurrence %+v", c)
				}
				used[c.Rank] = true
				for _, a := range c.Track.Artists {
					counts[a.ID]++
					if r.MaxPerArtist > 0 && counts[a.ID] > r.MaxPerArtist {
						t.Fatal("artist cap exceeded", a.ID)
					}
				}
				duration += *c.Track.Duration
			}
			if s.Section != r.Sections[j] || duration != s.Achieved || duration != s.Target-wantGap || s.Gap != wantGap || s.Excess != 0 {
				t.Fatal(s)
			}
			if wantGap > 0 && s.Excluded != (Exclusions{UnknownBPM: 1, OutsideBPM: 1}) {
				t.Fatal(s.Excluded)
			}
		}
	}
	t.Run("G03", func(t *testing.T) { measure(t, g03, gym, 0, false) })
	t.Run("G14", func(t *testing.T) { measure(t, g14, Rules{Sections: gym.Sections[1:2]}, 4*time.Minute, false) })
	t.Run("witness", func(t *testing.T) { measure(t, capacityPool(100, false)[:18], gym, 0, false) })
	for _, n := range []int{100, 1000} {
		for _, shuffle := range []bool{false, true} {
			t.Run(fmt.Sprintf("gym%d/shuffle=%t", n, shuffle), func(t *testing.T) { measure(t, capacityPool(n, shuffle), gym, 0, true) })
		}
	}
}

func TestG18SharedCapacity(t *testing.T) {
	pool := credited("A", "A", "A", "A", "B", "B", "B", "C")
	r := Rules{Sections: []Section{{Target: 40 * time.Minute}}}
	allocation, err := Build(pool, r)
	if err != nil {
		t.Fatal(err)
	}
	r.SpaceArtists = true
	proof, err := Build(pool, r)
	if err != nil || proof.States <= allocation.States+1 {
		t.Fatal(proof, err)
	}
	for _, limit := range []int{allocation.States + 1, proof.States - 1, proof.States} {
		start := time.Now()
		got, err := build(pool, r, limit)
		t.Logf("allocation=%d combined budget=%d elapsed=%v error=%v", allocation.States, limit, time.Since(start), err)
		if limit == proof.States {
			if err != nil || !reflect.DeepEqual(got, proof) {
				t.Fatal(got, err)
			}
		} else if err != ErrLimit || !reflect.DeepEqual(got, Selection{}) {
			t.Fatal(got, err)
		}
	}
}
