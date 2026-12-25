package edit

import (
	"errors"
	"slices"
	"testing"

	"tidal-cli/internal/music"
)

func TestE09I06ReplacementPairs(t *testing.T) {
	s := numberedPlaylist(4)
	p, err := Replace(s, []Replacement{{Position: 2, With: music.Track{ID: "1"}}, {Entry: "4", With: music.Track{ID: "X"}}})
	if err != nil {
		t.Fatal(err)
	}
	checkMapping(t, p, 1, 1, 1, 1)
	for i, slots := range [][]Slot{
		{{EntryID: "1"}, {Addition: 1}, {EntryID: "2"}, {EntryID: "3"}, {EntryID: "4"}},
		{{EntryID: "1"}, {Addition: 1}, {EntryID: "3"}, {EntryID: "4"}},
		{{EntryID: "1"}, {Addition: 1}, {EntryID: "3"}, {Addition: 3}, {EntryID: "4"}},
		{{EntryID: "1"}, {Addition: 1}, {EntryID: "3"}, {Addition: 3}},
	} {
		if !slices.Equal(p.Requests[i].Slots, slots) {
			t.Fatal(i, p.Requests[i].Slots)
		}
	}
	if p.After.Entries[1].Resource.ID != "1" || p.After.Entries[3].Resource.ID != "X" || s.Entries[1].ItemID != "2" {
		t.Fatal(p.After)
	}
}

func TestE09ReplacementLimitsAndIdentity(t *testing.T) {
	pair := Replacement{Position: 2, With: music.Track{ID: "X"}}
	var limit *LimitError
	if _, err := Replace(numberedPlaylist(100), []Replacement{pair}); !errors.As(err, &limit) || limit.Entries != 101 || limit.Requests != 2 {
		t.Fatal(err)
	}
	for _, pairs := range [][]Replacement{
		{pair, pair}, {{Position: 4, With: pair.With}}, {{Entry: "missing", With: pair.With}}, {{Position: 1, Entry: "1", With: pair.With}}, {{Position: 1}},
	} {
		if _, err := Replace(numberedPlaylist(3), pairs); err == nil {
			t.Fatal(pairs)
		}
	}
}
