package selection

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"tidal-cli/internal/music"
)

func assertFiltered(t *testing.T, input []Candidate, r Rules, want Exclusions, ids ...music.TrackID) SectionResult {
	t.Helper()
	if len(r.Sections) == 0 {
		r.Sections = []Section{{}}
	}
	got, err := Build(input, r)
	if err != nil || len(got.Sections) != 1 {
		t.Fatalf("Build: %+v, %v", got, err)
	}
	s := got.Sections[0]
	var selected []music.TrackID
	for _, c := range s.Selected {
		selected = append(selected, c.Track.ID)
	}
	if !slices.Equal(selected, ids) || s.Excluded != want {
		t.Fatalf("got %v %+v, want %v %+v", selected, s.Excluded, ids, want)
	}
	return s
}

func TestG01G13(t *testing.T) {
	r := Rules{Sections: []Section{{MinBPM: "130", MaxBPM: "145"}}}
	assertFiltered(t, fixture("129.9", "130", "138", "145", "145.1", ""), r, Exclusions{OutsideBPM: 2, UnknownBPM: 1}, "2", "3", "4")
	assertFiltered(t, fixture("138", "150", ""), r, Exclusions{OutsideBPM: 1, UnknownBPM: 1}, "1")
	assertFiltered(t, fixture("69", "276"), r, Exclusions{OutsideBPM: 2})
}

func TestG04SharedOrders(t *testing.T) {
	assertFiltered(t, fixture("135", "115", "125"), Rules{Order: "bpm"}, Exclusions{}, "2", "3", "1")
	data, err := os.ReadFile("../music/testdata/order.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples struct {
		Tracks []music.Track
		Orders map[string][]music.TrackID
	}
	if err = json.Unmarshal(data, &examples); err != nil || len(examples.Orders) != 13 {
		t.Fatalf("order fixture: %v", err)
	}
	var input []Candidate
	for i, track := range examples.Tracks {
		track.Availability = music.Available
		input = append(input, Candidate{Rank: i, Track: track})
	}
	for order, ids := range examples.Orders {
		t.Run(order, func(t *testing.T) { assertFiltered(t, input, Rules{Order: order}, Exclusions{}, ids...) })
	}
}

func TestG05(t *testing.T) {
	pool := fixture("", "", "", "")
	pool[0].Track.Key, pool[0].Track.Scale = "C", "major"
	pool[1].Track.Key, pool[1].Track.Scale = "C", "minor"
	pool[2].Track.Key, pool[2].Track.Scale = "D", "minor"
	assertFiltered(t, pool, Rules{Key: "C", Scale: "minor"}, Exclusions{Key: 2, Scale: 2}, "2")
	assertFiltered(t, pool, Rules{Key: "C"}, Exclusions{Key: 2}, "1", "2")
	assertFiltered(t, pool, Rules{Scale: "minor"}, Exclusions{Scale: 2}, "2", "3")
}
func TestG06(t *testing.T) {
	pool := fixture("", "", "", "", "")
	for i, date := range []string{"1999", "2000-01-01", "2009-12", "2010", ""} {
		pool[i].Track.ReleaseDate = date
	}
	assertFiltered(t, pool, Rules{MinYear: 2000, MaxYear: 2009}, Exclusions{Year: 3}, "2", "3")
}
func TestG07(t *testing.T) {
	pool := fixture("", "", "", "", "")
	for i, score := range []music.Popularity{"0.2", "0.5", "0.8", "", "0.50000000000000000001"} {
		pool[i].Track.Popularity = score
	}
	assertFiltered(t, pool, Rules{MaxPopularity: "0.5"}, Exclusions{MaxPopularity: 3}, "1", "2")
}
func TestG08(t *testing.T) {
	pool := fixture("", "", "")
	yes, no := true, false
	pool[0].Track.Explicit = &yes
	pool[1].Track.Explicit = &no
	assertFiltered(t, pool, Rules{Clean: true}, Exclusions{Clean: 2}, "2")
}
func TestAllCredits(t *testing.T) {
	pool := fixture("", "", "", "")
	pool[0].Track.Artists = []music.ArtistCredit{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	pool[1].Track.Artists = []music.ArtistCredit{{ID: "a"}}
	pool[2].Track.Artists = []music.ArtistCredit{{ID: "a"}, {}}
	assertFiltered(t, pool, Rules{ExcludedArtists: map[music.ArtistID]bool{"b": true, "c": true}}, Exclusions{ExcludeArtist: 3}, "2")
}
func TestOriginsAndRepeats(t *testing.T) {
	pool := fixture("135", "140", "115", "125")
	origins := []Origin{{1, 1, "e1", ""}, {1, 2, "e2", ""}, {2, 1, "", "seed"}}
	for i, o := range origins {
		pool[i].Track.ID = "a"
		pool[i].Origins = []Origin{o}
	}
	slices.Reverse(pool)
	s := assertFiltered(t, pool, Rules{Order: "bpm"}, Exclusions{Duplicate: 2}, "4", "a")
	if s.Selected[1].Track.BPM != "135" || !slices.Equal(s.Selected[1].Origins, origins) {
		t.Fatal(s.Selected)
	}
	s = assertFiltered(t, pool, Rules{KeepDuplicates: true}, Exclusions{}, "a", "a", "a", "4")
	for i, o := range origins {
		if !slices.Equal(s.Selected[i].Origins, []Origin{o}) {
			t.Fatal(s.Selected)
		}
	}
	r := Rules{ExcludedIDs: map[music.TrackID]bool{"a": true}}
	assertFiltered(t, pool, r, Exclusions{Duplicate: 2, ExcludedSource: 3}, "4")
	r.KeepDuplicates = true
	assertFiltered(t, pool, r, Exclusions{ExcludedSource: 3}, "4")
}

func TestG16Eligibility(t *testing.T) {
	pool := fixture("", "", "")
	for _, c := range pool {
		*c.Track.Duration = 4 * time.Minute
	}
	pool[1].Track.Availability = music.Unavailable
	pool[2].Track.Availability = music.UnknownAvailability
	want := Exclusions{Unavailable: 1, UnknownAvailability: 1}
	ranked, sections, err := prepare(pool, Rules{Sections: []Section{{Target: 12 * time.Minute}}})
	if err != nil || len(ranked) != 1 || ranked[0].Track.ID != "1" || !slices.Equal(ranked[0].options, []int{0}) || sections[0].Excluded != want {
		t.Fatalf("%+v %+v %v", ranked, sections, err)
	}
	pool[0].Track.Duration = nil
	s := assertFiltered(t, pool, Rules{}, want, "1")
	if !s.PartialDuration || s.Achieved != 0 {
		t.Fatal(s)
	}
}
func TestIndependentSectionCounts(t *testing.T) {
	pool := fixture("110", "")
	pool[0].Track.Duration = nil
	pool[1].Track.Availability = music.UnknownAvailability
	ranked, s, err := prepare(pool, workout())
	warm := Exclusions{UnknownDuration: 1, UnknownAvailability: 1, UnknownBPM: 1}
	other := warm
	other.OutsideBPM = 1
	if err != nil || len(ranked) != 0 || s[0].Excluded != warm || s[1].Excluded != other || s[2].Excluded != other {
		t.Fatalf("%+v %+v %v", ranked, s, err)
	}
}
func TestInvalidFilters(t *testing.T) {
	for _, r := range []Rules{{Order: "genre"}, {Order: "bpm:"}, {Order: "title:wrong"}, {MinYear: 2010, MaxYear: 2000}, {MaxPopularity: "1.1"}, {Sections: []Section{{MinBPM: "138", MaxBPM: "115"}}}} {
		if len(r.Sections) == 0 {
			r.Sections = []Section{{}}
		}
		if _, err := Build(nil, r); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
}

func TestZeroAndMissingDuration(t *testing.T) {
	pool := fixture("", "", "")
	*pool[0].Track.Duration = 0
	pool[1].Track.Duration = nil
	s := assertFiltered(t, pool, Rules{}, Exclusions{}, "1", "2", "3")
	if !s.PartialDuration || s.Achieved != 5*time.Minute {
		t.Fatal(s)
	}
	ranked, sections, err := prepare(pool, Rules{Sections: []Section{{Target: 5 * time.Minute}}})
	if err != nil || len(ranked) != 2 || ranked[0].Track.ID != "1" || sections[0].Excluded != (Exclusions{UnknownDuration: 1}) {
		t.Fatalf("%+v %+v %v", ranked, sections, err)
	}
}
