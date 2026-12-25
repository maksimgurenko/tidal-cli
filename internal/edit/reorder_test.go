package edit

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"tidal-cli/internal/music"
)

func reorderIDs(s music.Snapshot) []string {
	var ids []string
	for _, e := range s.Entries {
		ids = append(ids, string(e.ItemID))
	}
	return ids
}

func TestE08Move(t *testing.T) {
	s := removalSnapshot()
	s.Entries = s.Entries[:5]
	for _, tc := range []struct {
		positions []int
		before    int
		want      []string
		steps     [][2]music.ItemID
	}{
		{[]int{4, 3}, 1, []string{"a2", "c1", "a1", "b1", "v1"}, [][2]music.ItemID{{"c1", "a1"}, {"a2", "c1"}}},
		{[]int{3, 1}, 0, []string{"b1", "c1", "v1", "a1", "a2"}, [][2]music.ItemID{{"a2", ""}, {"a1", "a2"}}},
		{[]int{5, 2}, 4, []string{"a1", "a2", "b1", "v1", "c1"}, [][2]music.ItemID{{"v1", "c1"}, {"b1", "v1"}}},
		{[]int{2, 1}, 3, reorderIDs(s), nil},
		{[]int{5}, 0, reorderIDs(s), nil},
	} {
		p, err := Move(s, tc.positions, tc.before)
		if err != nil || !slices.Equal(reorderIDs(p.After), tc.want) || len(p.Changes) != len(tc.steps) || p.Validate() != nil {
			t.Fatal(tc, p.Changes, err)
		}
		for i, step := range tc.steps {
			c := p.Changes[i]
			if c.EntryID != step[0] || c.BeforeEntryID != step[1] || c.Request != i+1 {
				t.Fatal(c)
			}
		}
	}
	for _, bad := range []struct {
		positions []int
		before    int
	}{{nil, 1}, {[]int{2}, 2}, {[]int{3}, 6}, {[]int{0}, 1}, {[]int{6}, 1}, {[]int{2, 2}, 1}, {[]int{1}, -1}} {
		if _, err := Move(s, bad.positions, bad.before); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestE10E11FixedSlots(t *testing.T) {
	var fixture struct {
		Tracks []music.Track
		Orders map[string][]string
	}
	data, err := os.ReadFile("../music/testdata/order.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	s := music.Snapshot{ID: "P"}
	for i, tr := range fixture.Tracks {
		s.Entries = append(s.Entries, music.Occurrence{ItemID: music.ItemID(tr.ID), Track: &tr, Resource: tr.ResourceKey()})
		switch i {
		case 0:
			s.Entries = append(s.Entries, removalSnapshot().Entries[4])
		case 1:
			s.Entries = append(s.Entries, removalSnapshot().Entries[1])
		case 2:
			s.Entries = append(s.Entries, music.Occurrence{ItemID: "missing", Resource: music.ResourceKey{Type: music.Tracks, ID: "missing"}})
		}
	}
	for i := range s.Entries {
		s.Entries[i].Position = i + 1
		s.Entries[i].PlaylistID = s.ID
	}
	check := func(t *testing.T, p PlanResult, err error, want []string) {
		t.Helper()
		expected := []string{want[0], "v1", want[1], "b1", want[2], "missing", want[3], want[4], want[5]}
		if err != nil || !slices.Equal(reorderIDs(p.After), expected) || p.Validate() != nil {
			t.Fatal(err, reorderIDs(p.After), expected)
		}
		for _, c := range p.Changes {
			if c.EntryID == "b1" || c.EntryID == "v1" || c.EntryID == "missing" {
				t.Fatal(c)
			}
		}
	}
	for order, want := range fixture.Orders {
		t.Run(order, func(t *testing.T) { p, err := Sort(s, order); check(t, p, err, want) })
	}
	p, err := ArrangeTracks(s, []int{8, 1, 7, 5, 3, 9})
	check(t, p, err, []string{"d", "a", "c", "b", "x", "y"})
	for _, bad := range [][]int{{1}, {1, 1, 5, 7, 8, 9}, {1, 2, 5, 7, 8, 9}} {
		if _, err := ArrangeTracks(s, bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestE17Reverse(t *testing.T) {
	s := music.Snapshot{ID: "P"}
	for i := 1; i <= 22; i++ {
		id := fmt.Sprint(i)
		track := &music.Track{ID: music.TrackID(id), BPM: music.BPM(id)}
		s.Entries = append(s.Entries, music.Occurrence{PlaylistID: s.ID, Position: i, ItemID: music.ItemID(id), Resource: track.ResourceKey(), Track: track})
	}
	p, err := Sort(s, "bpm:desc")
	if err != nil || len(p.Requests) != 21 || len(p.Changes) != 21 || p.Validate() != nil {
		t.Fatal(err, p.Changes)
	}
	var anchor music.ItemID
	for i, c := range p.Changes {
		if c.Number != i+1 || c.Request != c.Number || c.EntryID != s.Entries[i].ItemID || c.BeforeEntryID != anchor || p.After.Entries[21-i].ItemID != c.EntryID {
			t.Fatal(c)
		}
		anchor = c.EntryID
	}
}
