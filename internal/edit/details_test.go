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
