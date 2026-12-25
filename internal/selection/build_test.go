package selection

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"tidal-cli/internal/music"
)

func fixture(bpms ...music.BPM) []Candidate {
	out := make([]Candidate, len(bpms))
	for i, b := range bpms {
		length := 5 * time.Minute
		out[i] = Candidate{Rank: i, Track: music.Track{
			ID: music.TrackID(fmt.Sprint(i + 1)), BPM: b, Duration: &length, Availability: music.Available,
		}}
	}
	return out
}

func workout() Rules {
	return Rules{Sections: []Section{
		{"warm", 10 * time.Minute, "100", "115"},
		{"workout", 40 * time.Minute, "130", "145"},
		{"cool", 10 * time.Minute, "90", "105"},
	}}
}

func TestG03(t *testing.T) {
	rules := workout()
	pool := fixture("110", "115", "138", "138", "138", "138", "138", "138", "138", "138", "90", "95")
	for _, tc := range []struct {
		name string
		want [][]music.TrackID
	}{
		{"original", [][]music.TrackID{{"1", "2"}, {"3", "4", "5", "6", "7", "8", "9", "10"}, {"11", "12"}}},
		{"reversed ranks", [][]music.TrackID{{"2", "1"}, {"10", "9", "8", "7", "6", "5", "4", "3"}, {"12", "11"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkFit(t, pool, rules, tc.want)
		})
		for i := range pool {
			pool[i].Rank = len(pool) - 1 - i
		}
	}
}

func checkFit(t *testing.T, pool []Candidate, rules Rules, want [][]music.TrackID) {
	t.Helper()
	before := slices.Clone(pool)
	got, err := Build(pool, rules)
	if err != nil || len(got.Sections) != len(want) {
		t.Fatalf("Build = %+v, %v", got, err)
	}
	again, err := Build(pool, rules)
	if err != nil || !reflect.DeepEqual(again, got) || !reflect.DeepEqual(before, pool) {
		t.Fatal("Build changed its input or result")
	}
	for i, s := range got.Sections {
		rule := rules.Sections[i]
		if s.Section != rule || s.Achieved != rule.Target || s.Gap != 0 {
			t.Errorf("section %d = %+v, want exact %+v", i, s, rule)
		}
		var ids []music.TrackID
		var total time.Duration
		for _, c := range s.Selected {
			ids = append(ids, c.Track.ID)
			total += *c.Track.Duration
			b := c.Track.BPM.Value()
			if b.Cmp(rule.MinBPM.Value()) < 0 || b.Cmp(rule.MaxBPM.Value()) > 0 {
				t.Errorf("%s outside %s", c.Track.BPM, rule.Label)
			}
		}
		if !slices.Equal(ids, want[i]) || total != rule.Target {
			t.Errorf("%s got %v (%s), want %v (%s)", s.Label, ids, total, want[i], rule.Target)
		}
	}
}

func TestOverlap(t *testing.T) {
	s := workout().Sections
	checkFit(t, fixture("100", "100", "115", "115"), Rules{Sections: []Section{s[0], s[2]}}, [][]music.TrackID{{"3", "4"}, {"1", "2"}})
}

func TestWholeTracksAndExactBounds(t *testing.T) {
	pool := fixture("129.99999999999999999", "145.00000000000000001", "138", "130", "145")
	*pool[3].Track.Duration = 203 * time.Second
	*pool[4].Track.Duration = 397 * time.Second
	checkFit(t, pool, Rules{Sections: []Section{{"run", 600 * time.Second, "130", "145"}}}, [][]music.TrackID{{"4", "5"}})
}

func TestExactSearchFailure(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want error
	}{{1, ErrNoExactFit}, {20, ErrLimit}} {
		bpms := make([]music.BPM, tc.n)
		for i := range bpms {
			bpms[i] = "100"
		}
		got, err := Build(fixture(bpms...), Rules{Sections: []Section{{"warm", 101 * time.Minute, "100", "115"}}})
		if err != tc.want || !reflect.DeepEqual(got, Selection{}) {
			t.Errorf("n=%d got %+v, %v, want no result and %v", tc.n, got, err, tc.want)
		}
	}
}

func TestIncompleteFixtureRejected(t *testing.T) {
	for _, change := range []func(*music.Track){
		func(track *music.Track) { track.ID = "1" },
		func(track *music.Track) { track.BPM = "" },
		func(track *music.Track) { track.Duration = nil },
		func(track *music.Track) { track.Availability = music.Unavailable },
		func(track *music.Track) { track.Availability = music.UnknownAvailability },
	} {
		pool := fixture("100", "115")
		change(&pool[1].Track)
		if got, err := Build(pool, Rules{Sections: workout().Sections[:1]}); err == nil || got.Sections != nil {
			t.Errorf("accepted invalid fixture %+v", pool)
		}
	}
}
