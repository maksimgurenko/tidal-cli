package edit

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"tidal-cli/internal/music"
)

func numberedPlaylist(n int) music.Snapshot {
	s := music.Snapshot{ID: "p"}
	for i := 1; i <= n; i++ {
		id := fmt.Sprint(i)
		s.Entries = append(s.Entries, music.Occurrence{Position: i, PlaylistID: s.ID, ItemID: music.ItemID(id), Resource: music.ResourceKey{Type: music.Tracks, ID: id}})
	}
	return s
}

func creationDraft(n int) Draft {
	d := Draft{Target: NewPlaylist, Operations: []Operation{{Op: OpCreate, Settings: Settings{Name: new("Gym"), Description: new(""), Visibility: new("UNLISTED")}}}, Skips: []Skip{{Input: 1, Reason: "skipped"}}}
	for i := range n {
		d.Operations = append(d.Operations, Operation{Op: OpAdd, Ref: music.ResourceKey{Type: music.Tracks, ID: "A"}, KeepDuplicates: true})
		d.Final = append(d.Final, Slot{Addition: i + 2})
	}
	return d
}

func checkMapping(t *testing.T, p PlanResult, counts ...int) {
	t.Helper()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(p.Requests) != len(counts) {
		t.Fatalf("got %d requests, want sizes %v", len(p.Requests), counts)
	}
	next := 1
	for i, count := range counts {
		r := p.Requests[i]
		if r.First != next || r.Last != next+count-1 {
			t.Fatalf("request %d covers %d–%d", i+1, r.First, r.Last)
		}
		for range count {
			c := p.Changes[next-1]
			if c.Number != next || c.Request != i+1 {
				t.Fatalf("wrong mapping for change %d: %+v", next, c)
			}
			next++
		}
	}
	if len(p.Changes) != next-1 {
		t.Fatal("unmapped change")
	}
}

func TestBatchBoundaries(t *testing.T) {
	for _, n := range []int{49, 50, 51, 52, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			sizes := []int{min(n, 50)}
			if n > 50 {
				sizes = append(sizes, n-50)
			}
			d := creationDraft(n)
			p, err := Compile(d)
			if err != nil {
				t.Fatal(err)
			}
			checkMapping(t, p, append([]int{1}, sizes...)...)
			if len(p.Skips) != 1 || p.Target != NewPlaylist || p.After.ID != "" || p.After.Name != "Gym" {
				t.Fatal("unexpected creation")
			}
			for _, r := range p.Requests {
				if !slices.Equal(r.Slots, d.Final[:r.Last-1]) || len(r.After.Entries) != r.Last-1 {
					t.Fatal("wrong intermediate slots")
				}
				for i, e := range r.After.Entries {
					if e.Position != i+1 || e.ItemID != "" || e.Resource.ID != "A" {
						t.Fatalf("unexpected addition: %+v", e)
					}
				}
			}
			positions := make([]int, n)
			for i := range positions {
				positions[i] = n - i
			}
			p, err = Plan(Remove{PlaylistID: "p", Positions: positions}, []music.Snapshot{numberedPlaylist(n)})
			if err != nil {
				t.Fatal(err)
			}
			checkMapping(t, p, sizes...)
			for i, c := range p.Changes {
				if string(c.EntryID) != fmt.Sprint(i+1) {
					t.Fatal("wrong payload order")
				}
			}
			for _, r := range p.Requests {
				if len(r.After.Entries) != n-r.Last {
					t.Fatal("incorrect remaining count")
				}
			}
		})
	}
}

func TestE18Limits(t *testing.T) {
	for _, n := range []int{25, 26} {
		d := Draft{Target: Collection}
		for i := range n {
			d.Operations = append(d.Operations, Operation{Op: OpSave, Ref: music.ResourceKey{Type: music.Tracks, ID: fmt.Sprint(i)}})
		}
		if n == 26 {
			checkLimit(t, d, 0, 26)
			continue
		}
		p, err := Compile(d)
		if err != nil {
			t.Fatal(err)
		}
		checkMapping(t, p, slices.Repeat([]int{1}, n)...)
	}
	checkLimit(t, creationDraft(101), 101, 4)
	checkLimit(t, Draft{Target: Playlist, Before: numberedPlaylist(101), Operations: []Operation{{Op: OpDelete}}}, 101, 1)
	s := numberedPlaylist(100)
	d := Draft{Target: Playlist, Before: s, Operations: []Operation{
		{Op: OpAdd, BeforeEntryID: "1", Ref: music.ResourceKey{Type: music.Tracks, ID: "X"}, Separate: true},
		{Op: OpRemove, EntryID: "1", Ref: s.Entries[0].Resource, Separate: true},
		{Op: OpRemove, EntryID: "2", Ref: s.Entries[1].Resource},
	}, Final: append([]Slot{{Addition: 1}}, OriginalSlots(s)[2:]...)}
	checkLimit(t, d, 101, 3)
	d.Before.Entries = d.Before.Entries[:99]
	d.Final = d.Final[:98]
	p, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	checkMapping(t, p, 1, 1, 1)
	if len(p.Requests[0].After.Entries) != 100 || len(p.After.Entries) != 98 {
		t.Fatal("wrong replacement sizes")
	}
}

func checkLimit(t *testing.T, d Draft, entries, requests int) {
	t.Helper()
	p, err := Compile(d)
	var limit *LimitError
	if !errors.As(err, &limit) || limit.Entries != entries || limit.Requests != requests || !reflect.DeepEqual(p, PlanResult{}) {
		t.Fatalf("expected %d/%d rejection, got %v", entries, requests, err)
	}
	for _, part := range []string{fmt.Sprint(entries), fmt.Sprint(requests), "limit 100", "limit 25", "smaller edit"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("missing %s in %s", part, err)
		}
	}
}

func TestE17Moves(t *testing.T) {
	s := numberedPlaylist(22)
	d := Draft{Target: Playlist, Before: s, Final: OriginalSlots(s)}
	slices.Reverse(d.Final)
	var anchor music.ItemID
	for _, e := range s.Entries[:21] {
		d.Operations = append(d.Operations, Operation{Op: OpMove, EntryID: e.ItemID, Ref: e.Resource, BeforeEntryID: anchor})
		anchor = e.ItemID
	}
	p, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	checkMapping(t, p, slices.Repeat([]int{1}, 21)...)
	for i, r := range p.Requests {
		if !slices.Equal(r.Slots[21-i:], d.Final[21-i:]) || r.After.Entries[0].ItemID != s.Entries[i+1].ItemID {
			t.Fatalf("wrong request %d", i+1)
		}
	}
}

func TestAnchorsAndMetadata(t *testing.T) {
	s := numberedPlaylist(2)
	d := Draft{Target: Playlist, Before: s, Operations: []Operation{{Op: OpEdit, Settings: Settings{Name: new("Gym")}}}}
	for i, anchor := range []music.ItemID{"2", "2", "2", ""} {
		d.Operations = append(d.Operations, Operation{Op: OpAdd, BeforeEntryID: anchor, Ref: music.ResourceKey{Type: music.Tracks, ID: fmt.Sprint(i + 3)}, KeepDuplicates: i == 2})
	}
	d.Final = []Slot{{EntryID: "1"}, {Addition: 2}, {Addition: 3}, {Addition: 4}, {EntryID: "2"}, {Addition: 5}}
	p, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	checkMapping(t, p, 1, 2, 1, 1)
	for i, e := range p.After.Entries {
		if e.Resource.ID != string("134526"[i]) || e.Position != i+1 {
			t.Fatalf("wrong order: %+v", e)
		}
	}
	d.Operations = append(d.Operations, Operation{Op: OpDelete})
	d.Final = nil
	p, err = Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	checkMapping(t, p, 1, 2, 1, 1, 1)
	if !p.After.Equal(music.Snapshot{}) || p.Requests[0].After.Name != "Gym" {
		t.Fatal("wrong metadata or deletion")
	}
}

func TestInvalidSimulations(t *testing.T) {
	s := numberedPlaylist(2)
	e := s.Entries[0]
	remove := Operation{Op: OpRemove, EntryID: e.ItemID, Ref: e.Resource}
	for _, ops := range [][]Operation{
		{remove, remove}, {{Op: OpRemove, EntryID: "2", Ref: e.Resource}}, {{Op: OpMove, EntryID: "1", Ref: e.Resource, BeforeEntryID: "1"}},
		{remove, {Op: OpAdd, Ref: e.Resource, BeforeEntryID: "1"}}, {{Op: OpDelete}, remove}, {{Op: OpSave, Ref: e.Resource}}, {{Op: "read"}},
	} {
		if _, err := Compile(Draft{Target: Playlist, Before: s, Operations: ops}); err == nil || strings.Contains(err.Error(), "intended order") {
			t.Fatalf("invalid operation accepted: %v", ops)
		}
	}
	d := creationDraft(2)
	slices.Reverse(d.Final)
	if _, err := Compile(d); err == nil {
		t.Fatal("accepted reversed repeats")
	}
	for _, mutate := range []func(*PlanResult){
		func(p *PlanResult) { p.Changes[1].Number++ },
		func(p *PlanResult) { p.Changes[1].Request++ },
		func(p *PlanResult) { p.Requests[1].First++ },
		func(p *PlanResult) { p.Requests[1].Slots[1].Addition++ },
		func(p *PlanResult) { p.Requests[1].After.Entries[0].Resource.ID = "changed" },
		func(p *PlanResult) { p.After.Name = "changed" },
	} {
		p, err := Compile(creationDraft(52))
		if err != nil {
			t.Fatal(err)
		}
		mutate(&p)
		if p.Validate() == nil {
			t.Fatal("accepted inconsistent plan")
		}
	}
}
