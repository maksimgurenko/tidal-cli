package music

import (
	"reflect"
	"testing"
	"time"
)

func reportList(id PlaylistID, ids string) Snapshot {
	s := Snapshot{ID: id}
	for i, c := range ids {
		t := &Track{ID: TrackID(c)}
		s.Entries = append(s.Entries, Occurrence{Position: i + 1, Resource: t.ResourceKey(), Track: t})
	}
	return s
}

func TestH01H04SummaryAndCredits(t *testing.T) {
	s := reportList("p7", "ABA")
	d := 4 * time.Minute
	for _, e := range s.Entries {
		e.Track.Duration = &d
		e.Track.Artists = []ArtistCredit{{ID: ArtistID(e.Resource.ID)}}
	}
	if got := Summarize(s); !reflect.DeepEqual(got, Summary{12 * time.Minute, false, 3, 2, 1, map[string]int{}}) {
		t.Fatal(got)
	}
	s.Entries[1].Track.Artists = append(s.Entries[1].Track.Artists, ArtistCredit{ID: "A"}, ArtistCredit{ID: "A"})
	s.Entries = append(s.Entries, Occurrence{Resource: ResourceKey{Type: Videos}}, Occurrence{Resource: ResourceKey{Type: Tracks, ID: "C"}})
	if got := Summarize(s); !got.PartialDuration || got.OtherCounts[Videos] != 1 || got.TrackCount != 4 {
		t.Fatal(got)
	}
	n, a := ArtistShares(s)
	if n != 4 || len(a) != 2 || a[0].Count != 3 || a[0].Percent != 75 || a[1].Percent != 25 {
		t.Fatal(n, a)
	}
}

func TestH02H03Tempo(t *testing.T) {
	for _, tc := range []struct {
		bpms []BPM
		want []string
	}{
		{[]BPM{"110", "120", "160", ""}, []string{"110", "120", "130", "160"}},
		{[]BPM{"145.5", "", "110.1", ""}, []string{"110.1", "127.8", "127.8", "145.5"}},
		{[]BPM{"", "", "", ""}, nil},
	} {
		s := reportList("p", "ABCD")
		n := 0
		for i, b := range tc.bpms {
			s.Entries[i].Track.BPM = b
			if b != "" {
				n++
			}
		}
		r := Tempo(s)
		if r.Known != n || r.TrackCount != 4 {
			t.Fatal(r)
		}
		if n == 0 {
			if r.Min != nil || r.Median != nil || r.Mean != nil || r.Max != nil {
				t.Fatal(r)
			}
		} else if r.Min.Cmp(BPM(tc.want[0]).Value()) != 0 || r.Median.Cmp(BPM(tc.want[1]).Value()) != 0 || r.Mean.Cmp(BPM(tc.want[2]).Value()) != 0 || r.Max.Cmp(BPM(tc.want[3]).Value()) != 0 {
			t.Fatal(r)
		}
		for i, p := range TempoPositions(s) {
			if p.BPM != tc.bpms[i] || p.Position != i+1 {
				t.Fatal(p)
			}
		}
	}
}

func TestH06H07DistinctIDs(t *testing.T) {
	a, b := reportList("p", "ABB"), reportList("q", "BC")
	r := Compare(a, b)
	if !reflect.DeepEqual(r.Shared, []TrackID{"B"}) || !reflect.DeepEqual(r.LeftOnly, []TrackID{"A"}) || !reflect.DeepEqual(r.RightOnly, []TrackID{"C"}) || *r.Overlap != 1.0/3 {
		t.Fatal(r)
	}
	if Compare(Snapshot{}, Snapshot{}).Overlap != nil {
		t.Fatal("empty union")
	}
	a = reportList("p", "AAB")
	if got := Reuse([]Snapshot{a, b, a}); !reflect.DeepEqual(got, []ReusedTrack{{"B", []PlaylistID{"p", "q"}}, {"A", []PlaylistID{"p"}}, {"C", []PlaylistID{"q"}}}) {
		t.Fatal(got)
	}
}

func TestH05ReleaseOrder(t *testing.T) {
	s := reportList("p", "ABCD")
	s.Entries[0].Track.ReleaseDate = "2024"
	s.Entries[1].Track = nil
	s.Entries[2].Track.ReleaseDate = "1997-05-01"
	s.Entries[3].Track.ReleaseDate = "2023-01"
	recent, older := 2020, 1990
	if got := Releases(s); !reflect.DeepEqual(got, []ReleaseGroup{{&recent, 2}, {nil, 1}, {&older, 1}}) {
		t.Fatal(got)
	}
}
