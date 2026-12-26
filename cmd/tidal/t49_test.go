package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

// Each move puts the current last occurrence at the front. Derive each
// expected rotation directly from its step number, independently of edit.
func rotated49(step int) []removalItem {
	var items []removalItem
	for i := range 100 {
		n := (100+i-step)%100 + 1
		items = append(items, removalItem{strconv.Itoa(100 + n), fmt.Sprintf("slot-%d", n)})
	}
	return items
}

func tail49(n int) []int {
	var pos []int
	for i := 101 - n; i <= 100; i++ {
		pos = append(pos, i)
	}
	return pos
}

func TestT49E17E18Planner(t *testing.T) {
	s := music.Snapshot{ID: "p7", Name: "Gym", Visibility: "UNLISTED", OwnerID: "u1"}
	for i, e := range rotated49(0) {
		tr := music.Track{ID: music.TrackID(e.track)}
		s.Entries = append(s.Entries, music.Occurrence{PlaylistID: s.ID, Position: i + 1, Resource: tr.ResourceKey(), ItemID: music.ItemID(e.entry), Track: &tr})
	}
	plan, err := edit.Move(s, tail49(25), 1)
	if err != nil || len(plan.Requests) != 25 || len(plan.Changes) != 25 {
		t.Fatal(err, len(plan.Requests), len(plan.Changes))
	}
	for i, r := range plan.Requests {
		if r.First != i+1 || r.Last != i+1 || len(r.After.Entries) != 100 {
			t.Fatal(i, r.First, r.Last, len(r.After.Entries))
		}
		for j, w := range rotated49(i + 1) {
			got := r.After.Entries[j]
			if got.Resource.ID != w.track || string(got.ItemID) != w.entry {
				t.Fatal(i, j, got, w)
			}
		}
	}
	var limit *edit.LimitError
	if _, err := edit.Move(s, tail49(26), 1); !errors.As(err, &limit) || limit.Entries != 100 || limit.Requests != 26 {
		t.Fatal(err)
	}
	pairs := []edit.Replacement{{Position: 1, With: music.Track{ID: "999"}}}
	if _, err := edit.Replace(s, pairs); !errors.As(err, &limit) || limit.Entries != 101 || limit.Requests != 2 {
		t.Fatal(err)
	}
	s.Entries = s.Entries[:99]
	p, err := edit.Replace(s, pairs)
	if err != nil || len(p.Requests) != 2 || len(p.Requests[0].After.Entries) != 100 || len(p.Requests[1].After.Entries) != 99 {
		t.Fatal(err, p.Requests)
	}
}

type traffic49 struct {
	reads, pages, writes   int
	identity, refresh, app int64
}

func counts49(f *editRecorder) traffic49 {
	f.Lock()
	defer f.Unlock()
	return traffic49{f.reads, len(f.pages), len(f.writes), f.sessions.identity.Load(), f.sessions.refresh.Load(), f.sessions.app.Load()}
}

func (a traffic49) since(b traffic49) traffic49 {
	return traffic49{a.reads - b.reads, a.pages - b.pages, a.writes - b.writes, a.identity - b.identity, a.refresh - b.refresh, a.app - b.app}
}

func move49(n int) string {
	var positions []string
	for _, pos := range tail49(n) {
		positions = append(positions, strconv.Itoa(pos))
	}
	return "move p7 --positions " + strings.Join(positions, ",") + " --before 1"
}

func TestT49E18J09J12Smoke(t *testing.T) {
	f := (&disposable{pageSize: 20}).editor(t)
	create := f.preview(t, "create Gym", "create", "")
	f.verify(t, create, "approve "+create.ID, "")
	var tracks []string
	for _, e := range rotated49(0) {
		tracks = append(tracks, e.track)
	}
	start := itemOrder(rotated49(0))
	beforeAdd := counts49(f)
	add := f.preview(t, "add p7 "+strings.Join(tracks, " "), strings.TrimSpace(strings.Repeat("add ", 100)), start)
	if got := counts49(f).since(beforeAdd); got.app != 1 || got.reads != 204 || got.writes != 0 {
		t.Fatalf("unexpected add preview traffic %+v", got)
	}
	f.verify(t, add, "approve "+add.ID, start)
	for _, tc := range []struct{ cmd, want string }{
		{move49(26), "26 mutation requests (limit 25)"},
		{"add p7 999", "101 entries (limit 100)"},
		{"replace p7 --position 1 --with 999", "101 entries (limit 100)"},
	} {
		_, diag := writeChild(t, f.catalogFixture, "", 4, "playlist "+tc.cmd+" --json")
		list, _ := f.run(t, 0, "proposal", "list", "--json")
		if !strings.Contains(diag, tc.want) || !strings.Contains(list, `"data":[]`) || counts49(f).writes != 3 {
			t.Fatal(diag, list)
		}
	}
	final := itemOrder(rotated49(25))
	base := counts49(f)
	p := f.preview(t, move49(25), strings.TrimSpace(strings.Repeat("move ", 25)), final)
	for i, c := range p.Changes {
		before := rotated49(i)
		if c.EntryID != before[99].entry || c.BeforeEntryID != before[0].entry {
			t.Fatal(i, c)
		}
	}
	preview := counts49(f)
	begin := time.Now()
	approveEdit(t, f.catalogFixture, p, "approve "+p.ID)
	elapsed := time.Since(begin)
	applied := counts49(f)
	readOrder(t, f.catalogFixture, "p7", final)
	total := time.Since(begin)
	checked := counts49(f)
	t.Logf("id=%s preview=%+v approval=%+v independent=%+v approval=%s total=%s", p.ID, preview.since(base), applied.since(preview), checked.since(applied), elapsed, total)
	// Two traversals per precheck and readback. Each includes metadata
	// and five pages. The status check adds one session to the fifty.
	if got := applied.since(preview); got != (traffic49{reads: 600, pages: 500, writes: 25, identity: 51, refresh: 51}) {
		t.Fatalf("unexpected approval traffic %+v", got)
	}
	if total > 30*time.Minute {
		t.Fatal("capacity deadline missed")
	}
	checkMoves49(t, f, preview, applied)
	cleanup := f.preview(t, "delete p7", "delete", "")
	f.verify(t, cleanup, "approve "+cleanup.ID, "")
}

func checkMoves49(t *testing.T, f *editRecorder, preview, applied traffic49) {
	t.Helper()
	f.Lock()
	defer f.Unlock()
	if !slices.Equal(f.entries, rotated49(25)) {
		t.Fatal(f.writes, f.entries)
	}
	for _, w := range f.writes[preview.writes:] {
		if w != "PATCH /v2/playlists/p7/relationships/items" {
			t.Fatal(w)
		}
	}
	var expected []string
	for i := range 25 {
		for _, step := range []int{i, i, i + 1, i + 1} {
			for page := range slices.Chunk(rotated49(step), f.pageSize) {
				expected = append(expected, itemOrder(page))
			}
		}
	}
	if !slices.Equal(expected, f.pages[preview.pages:applied.pages]) {
		t.Fatalf("prechecks and readbacks differ, got %d pages want %d", applied.pages-preview.pages, len(expected))
	}
}
