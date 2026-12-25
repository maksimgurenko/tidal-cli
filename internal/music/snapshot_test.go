package music

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// The opening A,B,A,C also exercises the second-copy removal fixture.
func orderedSnapshot() Snapshot {
	a := Track{
		ID: "A", Title: "Run", Version: "Live", Artists: []ArtistCredit{{"7", "Ida"}, {"8", "Sol"}},
		Album: "Road", AlbumID: "31", ReleaseDate: "2020-01-01", BPM: "129.99",
		Key: "C", Scale: "minor", Duration: new(4 * time.Minute), Explicit: new(false), Popularity: "0",
		ISRC: "same", Quality: []string{"LOSSLESS"}, Moods: []string{}, Region: "MX", Availability: Available,
		Link: "https://tidal.com/track/A",
	}
	b := Track{ID: "B", ISRC: "same", Availability: Unavailable, Region: "MX", Alternatives: []TrackID{"A"}}
	c := Track{ID: "C", Duration: new(time.Duration(0))}
	return Snapshot{ID: "P", Name: "Gym", Description: new(""), Visibility: "UNLISTED", Entries: []Occurrence{
		{PlaylistID: "P", Position: 1, Resource: a.ResourceKey(), ItemID: "a1", Track: &a},
		{PlaylistID: "P", Position: 2, Resource: b.ResourceKey(), ItemID: "b1", Track: &b, AccessLimitation: "restricted"},
		{PlaylistID: "P", Position: 3, Resource: a.ResourceKey(), ItemID: "a2", Track: &a},
		{PlaylistID: "P", Position: 4, Resource: c.ResourceKey(), ItemID: "c1", Track: &c},
		{PlaylistID: "P", Position: 5, Resource: ResourceKey{Videos, "A"}, ItemID: "v1", Other: &Media{Title: "Run", Duration: new(1500 * time.Millisecond)}},
		{PlaylistID: "P", Position: 6, Resource: ResourceKey{"future", "A"}},
	}}
}

func TestD04B01RoundTrip(t *testing.T) {
	s := orderedSnapshot()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var got Snapshot
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Equal(s) || !reflect.DeepEqual(got, s) {
		t.Fatalf("lost ordered details: %+v", got)
	}
	keys := map[ResourceKey]bool{}
	for _, e := range got.Entries {
		keys[e.Resource] = true
	}
	if len(keys) != 5 {
		t.Fatalf("wrong resource identities: %v", keys)
	}
	if d, partial := got.Duration(); d != 8*time.Minute+1500*time.Millisecond || !partial {
		t.Fatalf("duration %v partial %v", d, partial)
	}
	got.Entries = got.Entries[2:5]
	if d, partial := got.Duration(); d != 4*time.Minute+1500*time.Millisecond || partial {
		t.Fatalf("duration %v partial %v", d, partial)
	}
}

func TestE07B05G16SnapshotEqual(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Snapshot)
		equal  bool
	}{
		{"independent values", func(s *Snapshot) { s.Entries[0].Track.Duration = new(240 * time.Second) }, true},
		{"swap identical titles", func(s *Snapshot) { s.Entries[0].ItemID, s.Entries[2].ItemID = "a2", "a1" }, false},
		{"playlist", func(s *Snapshot) { s.Entries[0].PlaylistID = "Q" }, false},
		{"position", func(s *Snapshot) { s.Entries[0].Position = 3 }, false},
		{"resource type", func(s *Snapshot) { s.Entries[0].Resource.Type = Videos }, false},
		{"same ISRC", func(s *Snapshot) { s.Entries[0].Resource.ID = "B" }, false},
		{"missing duration vs zero", func(s *Snapshot) { s.Entries[3].Track.Duration = nil }, false},
		{"tempo boundary", func(s *Snapshot) { s.Entries[0].Track.BPM = "130" }, false},
		{"unknown tempo", func(s *Snapshot) { s.Entries[0].Track.BPM = "" }, false},
		{"unknown tags", func(s *Snapshot) { s.Entries[0].Track.Moods = nil }, false},
		{"unknown explicit", func(s *Snapshot) { s.Entries[0].Track.Explicit = nil }, false},
		{"unknown score", func(s *Snapshot) { s.Entries[0].Track.Popularity = "" }, false},
		{"unknown rights", func(s *Snapshot) { s.Entries[1].Track.Availability = UnknownAvailability }, false},
		{"artist ID", func(s *Snapshot) { s.Entries[0].Track.Artists[1].ID = "7" }, false},
		{"missing details", func(s *Snapshot) { s.Entries[1].Track = nil }, false},
		{"metadata", func(s *Snapshot) { s.Description = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := orderedSnapshot(), orderedSnapshot()
			tc.change(&b)
			if a.Equal(b) != tc.equal || b.Equal(a) != tc.equal {
				t.Errorf("want equality %v", tc.equal)
			}
		})
	}
}

func TestPopularity(t *testing.T) {
	for _, bad := range []Popularity{"", "-1", "1.00000000000000001", "1/2"} {
		if bad.Value() != nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if Popularity("0").Value().Sign() != 0 || Popularity("0.50000000000000001").Value().Cmp(Popularity("0.5").Value()) <= 0 {
		t.Fatal("lost popularity precision")
	}
}
