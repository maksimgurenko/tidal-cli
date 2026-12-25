package edit

import (
	"errors"
	"slices"
	"testing"

	"tidal-cli/internal/music"
)

func TestI06I07RefreshPositions(t *testing.T) {
	s := numberedPlaylist(100)
	for i, e := range s.Entries {
		s.Entries[i].Track = &music.Track{ID: music.TrackID(e.Resource.ID)}
	}
	var limit *LimitError
	if _, err := RefreshPositions(s, nil, 1); !errors.As(err, &limit) || limit.Entries != 101 {
		t.Fatal(err)
	}
	s.Entries = s.Entries[:50]
	if _, err := RefreshPositions(s, nil, 13); !errors.As(err, &limit) || limit.Requests != 26 {
		t.Fatal(err)
	}
	s.Entries[2].Resource.Type = music.Videos
	s.Entries[3].AccessLimitation = "restricted"
	s.Entries[5].Track.Availability = music.Unavailable
	s.Entries[6].Track = nil
	got, err := RefreshPositions(s, []int{1, 2}, 3)
	if err != nil || !slices.Equal(got, []int{5, 8, 9}) {
		t.Fatal(got, err)
	}
	if _, err := RefreshPositions(s, []int{1, 2}, 45); err == nil {
		t.Fatal("too few eligible slots")
	}
}
