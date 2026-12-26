package edit

import (
	"strings"
	"testing"

	"tidal-cli/internal/music"
)

func TestE02E03Details(t *testing.T) {
	s := removalSnapshot()
	s.Description = new("old")
	for _, settings := range []Settings{{}, {Name: new("")}, {Name: new(strings.Repeat("ç", 251))}, {Description: new(strings.Repeat("é", 501))}, {Visibility: new("private")}} {
		if _, err := Details(s, settings); err == nil {
			t.Error("accepted invalid settings", settings)
		}
	}
	p, err := Details(s, Settings{Name: new(s.Name), Description: new(""), Visibility: new(s.Visibility)})
	want := s
	want.Description = new("")
	if err != nil || !p.After.Equal(want) || len(p.Changes) != 1 || p.Changes[0].Settings.Name != nil || p.Changes[0].Settings.Visibility != nil {
		t.Fatal(p, err)
	}
	p, err = Details(s, Settings{Name: new(s.Name), Description: new("old"), Visibility: new(s.Visibility)})
	if err != nil || len(p.Changes) != 0 || !p.After.Equal(s) {
		t.Fatal(p, err)
	}
}

func TestE15E16ClearDelete(t *testing.T) {
	s := removalSnapshot()
	if _, err := Clear(s); err == nil {
		t.Fatal("accepted unknown removal")
	}
	s.Entries = s.Entries[:5]
	empty := s
	empty.Entries = []music.Occurrence{}
	p, err := Clear(s)
	if err != nil || !p.After.Equal(empty) || len(p.Changes) != len(s.Entries) {
		t.Fatal(p, err)
	}
	p, err = Clear(empty)
	if err != nil || len(p.Changes) != 0 || !p.After.Equal(empty) {
		t.Fatal(p, err)
	}
	s = removalSnapshot()
	p, err = Delete(s)
	if err != nil || !p.After.Equal(music.Snapshot{}) || len(p.Changes) != 1 || p.Changes[0].Op != OpDelete {
		t.Fatal(p, err)
	}
	s.Entries[0].ItemID = ""
	for _, plan := range []func(music.Snapshot) (PlanResult, error){Clear, Delete} {
		if _, err := plan(s); err == nil {
			t.Error("accepted missing occurrence ID")
		}
	}
}

func TestEntryRequestConstraints(t *testing.T) {
	s := numberedPlaylist(51)
	s.Entries[50].ItemID = music.ItemID(strings.Repeat("x", 37))
	if _, err := Clear(s); err == nil || !strings.Contains(err.Error(), "change 51") {
		t.Fatal(err)
	}
	if _, err := Move(s, []int{1}, 51); err == nil {
		t.Fatal("accepted long move anchor")
	}
	if _, err := Add(s, []music.Track{{ID: "extra"}}, 51, false); err == nil {
		t.Fatal("accepted long insert anchor")
	}
	if _, err := Add(s, []music.Track{{ID: "extra"}}, 52, false); err != nil {
		t.Fatal(err)
	}
	s.Entries[50].ItemID = music.ItemID(strings.Repeat("é", 36))
	if _, err := Clear(s); err != nil {
		t.Fatal(err)
	}
	s.Entries[50].Resource.Type = "future"
	if _, err := Move(s, []int{51}, 1); err == nil {
		t.Fatal("accepted unknown move")
	}
}
