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

func TestG02G14(t *testing.T) {
	pool := fixture(make([]music.BPM, 12)...)
	s := assertFiltered(t, pool, Rules{Sections: []Section{{Target: time.Hour}}}, Exclusions{}, "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12")
	if s.Achieved != time.Hour || s.Gap != 0 || s.Excess != 0 {
		t.Fatal(s)
	}
	for _, c := range pool {
		*c.Track.Duration = 3 * time.Minute
	}
	s = assertFiltered(t, pool, Rules{Sections: []Section{{Target: 40 * time.Minute}}}, Exclusions{}, "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12")
	if s.Achieved != 36*time.Minute || s.Gap != 4*time.Minute || s.Excess != 0 {
		t.Fatal(s)
	}
}

func TestG16Report(t *testing.T) {
	pool := fixture("", "", "")
	for _, c := range pool {
		*c.Track.Duration = 240 * time.Second
	}
	pool[1].Track.Availability = music.Unavailable
	pool[2].Track.Availability = music.UnknownAvailability
	s := assertFiltered(t, pool, Rules{Sections: []Section{{Target: 720 * time.Second}}}, Exclusions{Unavailable: 1, UnknownAvailability: 1}, "1")
	if s.Achieved != 240*time.Second || s.Gap != 480*time.Second || s.Excess != 0 || s.PartialDuration {
		t.Fatal(s)
	}
}

func TestTimedTies(t *testing.T) {
	r := Rules{Sections: []Section{{Target: 5 * time.Minute}}}
	pool := fixture("120", "110", "105")
	*pool[0].Track.Duration = 6 * time.Minute
	*pool[1].Track.Duration = 4 * time.Minute
	// Prefer a shorter duration even when the longer occurrence ranks first.
	assertFiltered(t, pool[:2], r, Exclusions{}, "2")
	s := assertFiltered(t, pool[:1], r, Exclusions{}, "1")
	if s.Gap != 0 || s.Excess != time.Minute {
		t.Fatal(s)
	}
	*pool[0].Track.Duration = 5 * time.Minute
	*pool[1].Track.Duration = 0
	assertFiltered(t, pool, r, Exclusions{}, "1")
	r.Order = "bpm"
	assertFiltered(t, pool, r, Exclusions{}, "3")
	// A zero before a positive duration wins by rank. A trailing zero loses by prefix.
	*pool[2].Track.Duration = 0
	assertFiltered(t, pool, r, Exclusions{}, "3", "2", "1")

	r = Rules{Sections: []Section{{Target: 5 * time.Minute}, {Target: 5 * time.Minute}}}
	got, err := Build(pool[:1], r)
	if err != nil || got.Sections[0].Gap != 0 || got.Sections[1].Gap != 5*time.Minute {
		t.Fatal(got, err)
	}
}

func credited(ids ...string) []Candidate {
	pool := fixture(make([]music.BPM, len(ids))...)
	for i, s := range ids {
		for _, id := range s {
			pool[i].Track.Artists = append(pool[i].Track.Artists, music.ArtistCredit{ID: music.ArtistID(string(id))})
		}
	}
	return pool
}

func TestG09G17(t *testing.T) {
	r := Rules{Count: 2, MaxPerArtist: 1, SpaceArtists: true}
	assertFiltered(t, credited("AB", "A", "B"), r, Exclusions{MaxPerArtist: 1}, "2", "3")
	assertFiltered(t, credited("AA", "B", "C", "AC"), r, Exclusions{MaxPerArtist: 1}, "1", "2")
	r.Count = 0
	r.MaxPerArtist = 2
	assertFiltered(t, credited("A", "A", "A"), r, Exclusions{MaxPerArtist: 1}, "1", "2")

	pool := credited("AB", "C", "B", "A", "D")
	for i, bpm := range []music.BPM{"110", "90", "100", "90", "90"} {
		pool[i].Track.BPM = bpm
	}
	r = Rules{MaxPerArtist: 1, Sections: []Section{{"warm", 5 * time.Minute, "100", "115"}, {"cool", 5 * time.Minute, "90", "105"}}}
	got, err := Build(pool, r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sections[0].Excluded.MaxPerArtist != 1 || got.Sections[1].Excluded.MaxPerArtist != 2 || got.Sections[0].Selected[0].Track.ID != "1" || got.Sections[1].Selected[0].Track.ID != "2" {
		t.Fatal(got)
	}
}

func TestG10(t *testing.T) {
	r := Rules{Sections: []Section{{}}, SpaceArtists: true}
	pool := credited("A", "A", "A", "B")
	assertFiltered(t, pool, r, Exclusions{}, "1", "2", "4", "3")
	got, err := Build(pool, r)
	if err != nil || !reflect.DeepEqual(got.Adjacent, []AdjacentPair{{1, 2, []music.ArtistID{"A"}}}) {
		t.Fatal(got, err)
	}
	r.Order = "duration"
	assertFiltered(t, pool, r, Exclusions{}, "1", "2", "3", "4")
	got, err = Build(pool, r)
	if err != nil || len(got.Adjacent) != 2 {
		t.Fatal(got, err)
	}
	r.Count = 2
	r.SpaceArtists = false
	got, err = Build(pool, r)
	if err != nil || got.States != 0 || len(got.Sections[0].Selected) != 2 {
		t.Fatal(got, err)
	}
}

func TestSpacingBoundary(t *testing.T) {
	pool := credited("ABC", "DCB", "E")
	pool[0].Track.BPM = "110"
	pool[1].Track.BPM = "90"
	pool[2].Track.BPM = "90"
	r := Rules{SpaceArtists: true, Sections: []Section{{"warm", 5 * time.Minute, "110", "115"}, {"cool", 10 * time.Minute, "90", "95"}}}
	got, err := Build(pool, r)
	if err != nil || len(got.Adjacent) != 0 || got.Sections[1].Selected[0].Track.ID != "3" {
		t.Fatal(got, err)
	}
	r.Order = "duration"
	got, err = Build(pool, r)
	if err != nil || !reflect.DeepEqual(got.Adjacent, []AdjacentPair{{1, 2, []music.ArtistID{"B", "C"}}}) {
		t.Fatal(got, err)
	}
}

func TestG18(t *testing.T) {
	// Allocation visits root, inclusion and pruned omission. Spacing visits
	// root and one complete order. The fifth state is enough, the fourth isn't.
	r := Rules{Sections: []Section{{Target: 5 * time.Minute}}, SpaceArtists: true}
	for _, limit := range []int{2, 4, 5} {
		got, err := build(credited("A"), r, limit)
		if limit == 5 {
			if err != nil || got.States != 5 {
				t.Fatal(got, err)
			}
		} else if err != ErrLimit || !reflect.DeepEqual(got, Selection{}) {
			t.Fatal(got, err)
		}
	}
	r.Sections[0].Target = 61 * time.Minute
	got, err := Build(fixture(make([]music.BPM, 24)...), r)
	if err != ErrLimit || !reflect.DeepEqual(got, Selection{}) {
		t.Fatal(got, err)
	}
	got, err = Build(credited("A", "A", "A", "A", "A", "A", "A", "A", "A", "A"), Rules{Sections: []Section{{}}, SpaceArtists: true})
	if err != ErrLimit || !reflect.DeepEqual(got, Selection{}) {
		t.Fatal(got, err)
	}
}

func TestBudgetBoundary(t *testing.T) {
	b := budget{used: 999999, limit: stateLimit}
	if !b.visit() || b.visit() || b.used != 1000000 {
		t.Fatal(b)
	}
	// The branch omitting rank 1 is pruned before the second assignment.
	pool := credited("A", "B")
	r := Rules{Sections: []Section{{Target: 10 * time.Minute}}}
	got, err := Build(pool, r)
	if err != nil || got.States != 5 {
		t.Fatal(got, err)
	}
}

func TestInvalidLimitsAndOverflow(t *testing.T) {
	for _, r := range []Rules{
		{Sections: []Section{{}}, Count: -1},
		{Sections: []Section{{}}, MaxPerArtist: -1},
		{Sections: []Section{{Target: time.Minute}}, Count: 1},
		{Sections: []Section{{Target: 1<<63 - 1}, {Target: 1}}},
	} {
		if _, err := Build(nil, r); err == nil {
			t.Fatal(r)
		}
	}
	pool := fixture("", "")
	*pool[0].Track.Duration = 1<<63 - 1
	if _, err := Build(pool, Rules{Sections: []Section{{Target: time.Minute}}}); err == nil {
		t.Fatal("duration overflow accepted")
	}
}
