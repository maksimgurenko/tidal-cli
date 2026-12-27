package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type reviewedEdit struct {
	ID, AccountID, State, Target string
	Deadline                     time.Time
	Changes                      []struct{ Op, Ref, EntryID, BeforeEntryID string }
	Before, After                *reviewedList
}
type reviewedList struct {
	Name, Description, Visibility string
	Entries                       []struct{ ID, EntryID string }
}

func checkEditGrants(t *testing.T, f catalogFixture, target string) {
	t.Helper()
	out, _ := f.run(t, 0, "auth", "status", "--json")
	var status struct {
		Data []struct {
			AccountID, Region string
			Grants            []string
		}
	}
	if json.Unmarshal([]byte(out), &status) != nil || len(status.Data) != 1 {
		t.Fatal(out)
	}
	me := status.Data[0]
	required := []string{"user.read", "playlists.read", "playlists.write", "collection.read"}
	if target == "collection" {
		required = []string{"user.read", "collection.read", "collection.write"}
	}
	for _, g := range required {
		if me.AccountID != "u1" || me.Region != "MX" || !slices.Contains(me.Grants, g) {
			t.Fatal(out)
		}
	}
}

func inspectEdit(t *testing.T, f catalogFixture, command, target, operations string) reviewedEdit {
	t.Helper()
	checkEditGrants(t, f, target)
	option := ""
	if command == "playlist shuffle p7" {
		option = "shuffle"
	}
	out, _ := writeChild(t, f, option, 0, command+" --json")
	var preview, shown struct {
		Status string
		Data   []reviewedEdit
	}
	if json.Unmarshal([]byte(out), &preview) != nil || preview.Status != "preview" || len(preview.Data) != 1 {
		t.Fatal(command, out)
	}
	p := preview.Data[0]
	if _, err := hex.DecodeString(p.ID); err != nil || len(p.ID) != 64 || p.State != "pending" || p.AccountID != "u1" || p.Target != target {
		t.Fatal(command, out)
	}
	show, _ := f.run(t, 0, "proposal", "show", p.ID, "--json")
	if json.Unmarshal([]byte(show), &shown) != nil || !reflect.DeepEqual(shown.Data, preview.Data) {
		t.Fatal(out, show)
	}
	var ops []string
	for _, c := range p.Changes {
		ops = append(ops, c.Op)
	}
	if strings.Join(ops, " ") != operations {
		t.Fatal(command, operations, out)
	}
	return p
}

// The simulated reviewer names the entire inspected ID in a separate invocation.
func approveEdit(t *testing.T, f catalogFixture, p reviewedEdit, decision string) {
	t.Helper()
	if decision != "approve "+p.ID {
		t.Fatal("missing exact decision")
	}
	checkEditGrants(t, f, p.Target)
	out, _ := writeChild(t, f, "", 0, "proposal "+decision+" --json")
	var applied struct {
		Data []struct {
			ID, State string
			Verified  []int
			Created   struct{ ID, Link string }
		}
	}
	if json.Unmarshal([]byte(out), &applied) != nil || len(applied.Data) != 1 {
		t.Fatal(out)
	}
	r := applied.Data[0]
	if r.ID != p.ID || r.State != "verified" || len(r.Verified) != len(p.Changes) {
		t.Fatal(out)
	}
	for i, n := range r.Verified {
		if n != i+1 {
			t.Fatal(out)
		}
	}
	if p.Target == "new" && (r.Created.ID != "p7" || r.Created.Link != "https://tidal.com/playlist/p7") {
		t.Fatal(out)
	}
}

func readOrder(t *testing.T, f catalogFixture, id, want string) {
	t.Helper()
	rows := f.page(t, "entry", "playlist", "entries", id, "--all")
	var items []removalItem
	for _, r := range rows.Data {
		items = append(items, removalItem{r["id"].(string), r["entryId"].(string)})
	}
	if got := itemOrder(items); got != want {
		t.Fatalf("%s got %q want %q", id, got, want)
	}
}

func (f *editRecorder) preview(t *testing.T, cmd, ops, after string) reviewedEdit {
	t.Helper()
	target := "p7"
	if strings.HasPrefix(ops, "create") {
		target = "new"
	}
	f.Lock()
	before, n, issued := itemOrder(f.entries), len(f.writes), f.issued
	f.rights, f.complete = 0, 0
	f.Unlock()
	p := inspectEdit(t, f.catalogFixture, "playlist "+cmd, target, ops)
	f.Lock()
	defer f.Unlock()
	if n != len(f.writes) || (target == "p7" && (f.rights == 0 || f.complete == 0)) {
		t.Fatal("preview writes or missing ownership/order", cmd)
	}
	f.rights, f.complete = 0, 0
	if (p.Before == nil) != (target == "new") || (p.After == nil) != (ops == "delete") {
		t.Fatal(p)
	}
	order := func(list *reviewedList) string {
		var entries []removalItem
		if list != nil {
			for _, e := range list.Entries {
				id := e.EntryID
				if id == "" {
					issued++
					id = fmt.Sprintf("slot-%d", issued)
				}
				entries = append(entries, removalItem{e.ID, id})
			}
		}
		return itemOrder(entries)
	}
	if got := order(p.Before); got != before {
		t.Fatal(cmd, got, before)
	}
	if got := order(p.After); got != after {
		t.Fatal(cmd, got, after)
	}
	if target == "new" && (p.After.Name != "Gym" || p.After.Visibility != "UNLISTED") {
		t.Fatal(p.After)
	}
	if ops == "edit" && (p.After.Name != "Run" || p.After.Description != "New" || p.After.Visibility != "PUBLIC") {
		t.Fatal(p.After)
	}
	if strings.HasPrefix(cmd, "replace ") || strings.HasPrefix(cmd, "refresh ") {
		if p.Changes[0].BeforeEntryID == "" || p.Changes[0].BeforeEntryID != p.Changes[1].EntryID {
			t.Fatal(p)
		}
	}
	return p
}

func (f *editRecorder) verify(t *testing.T, p reviewedEdit, decision, want string) {
	t.Helper()
	start := time.Now()
	approveEdit(t, f.catalogFixture, p, decision)
	if p.After != nil {
		readOrder(t, f.catalogFixture, "p7", want)
		f.Lock()
		defer f.Unlock()
		if f.name != p.After.Name || f.description != p.After.Description || f.visibility != p.After.Visibility || itemOrder(f.entries) != want {
			t.Fatal("stored state", p.After, f.entries)
		}
	} else {
		rows := f.page(t, "playlist", "playlist", "list", "--scope", "owned", "--all")
		if len(rows.Data) != 0 {
			t.Fatal(rows)
		}
	}
	t.Logf("%s verified %d changes, %q in %s", p.ID, len(p.Changes), want, time.Since(start))
}

const (
	a48   = "101/slot-1"
	b48   = "102/slot-2"
	aba48 = a48 + " " + b48 + " 101/slot-3"
)

func TestT48PendingCreateShow(t *testing.T) {
	f := (&disposable{pageSize: 20}).editor(t)
	p := f.preview(t, "create Gym", "create", "")
	if !p.Deadline.Equal(f.now.Add(30 * time.Minute)) {
		t.Fatal("unexpected proposal deadline", p.Deadline)
	}
	out, _ := f.run(t, 0, "proposal", "show", p.ID, "--json")
	var shown struct {
		Status string
		Data   []map[string]any
	}
	if json.Unmarshal([]byte(out), &shown) != nil || shown.Status != "ok" || len(shown.Data) != 1 {
		t.Fatal(out)
	}
	row := shown.Data[0]
	if row["id"] != p.ID || row["state"] != "pending" || row["deadline"] != p.Deadline.UTC().Format(time.RFC3339Nano) {
		t.Fatal("inspection changed the pending proposal", out)
	}
	changes, ok := row["changes"].([]any)
	if !ok || len(changes) != 1 {
		t.Fatal("expected one change", out)
	}
	change, ok := changes[0].(map[string]any)
	if _, explicit := change["request"]; !ok || change["op"] != "create" || explicit {
		t.Fatal("unbatched create should use the change index as request number", out)
	}
	for _, key := range []string{"verified", "pending", "failed", "unverified", "created", "differences"} {
		if _, present := row[key]; present {
			t.Fatal("unexpected approval progress", key)
		}
	}
	f.Lock()
	defer f.Unlock()
	if len(f.writes) != 0 {
		t.Fatal("inspection dispatched a change")
	}
}

func TestT48Cancel(t *testing.T) {
	f := (&disposable{pageSize: 2, name: "Gym", visibility: "UNLISTED", entries: []removalItem{{"101", "kept"}}}).editor(t)
	p := f.preview(t, "delete p7", "delete", "")
	readOrder(t, f.catalogFixture, "p7", "101/kept")
	writeChild(t, f.catalogFixture, "cancel", 130, "proposal approve "+p.ID)
	f.run(t, 4, "proposal", "retry", p.ID)
	readOrder(t, f.catalogFixture, "p7", "101/kept")
	f.Lock()
	defer f.Unlock()
	if len(f.writes) != 0 || f.name != "Gym" {
		t.Fatal("cancelled cleanup changed state")
	}
	t.Log("cleanup outstanding by design, p7 retained")
}

func TestT48PlaylistSmoke(t *testing.T) {
	s := &disposable{pageSize: 2}
	f := s.editor(t)
	defer func() {
		if t.Failed() {
			s.Lock()
			defer s.Unlock()
			t.Log("check outstanding p7 cleanup", s.name, s.entries)
		}
	}()
	p := f.preview(t, "create Gym", "create", "")
	f.run(t, 0, "proposal", "reject", p.ID)
	f.run(t, 4, "proposal", "approve", p.ID)
	s.Lock()
	if len(f.writes) != 0 {
		t.Error("rejection dispatched")
	}
	s.Unlock()
	p = f.preview(t, "create Gym", "create", "")
	f.verify(t, p, "approve "+p.ID, "")
	p = f.preview(t, "add p7 101 102 101 --duplicates keep", "add add add", aba48)
	f.verify(t, p, "approve "+p.ID, aba48)
	const ba = "102/slot-2 101/slot-1 101/slot-3"
	p = f.preview(t, "move p7 --positions 2 --before 1", "move", ba)
	f.verify(t, p, "approve "+p.ID, ba)
	p = f.preview(t, "move p7 --positions 2 --before 1", "move", aba48)
	f.verify(t, p, "approve "+p.ID, aba48)
	f.swap(t)
	const ab = a48 + " " + b48
	for _, step := range []struct{ cmd, ops, want string }{
		{"remove p7 --positions 3", "remove", ab},
		{"edit p7 --name Run --description New --visibility public", "edit", ab},
		{"add p7 103 --at 2", "add", a48 + " 103/slot-4 " + b48},
		{"replace p7 --position 2 --with 105", "add remove", a48 + " 105/slot-5 " + b48},
		{"sort p7 --order title:desc", "move", "105/slot-5 " + b48 + " " + a48},
		{"shuffle p7", "move move", a48 + " " + b48 + " 105/slot-5"},
		{"copy p8 --positions 1 --to p7", "add", ab + " 105/slot-5 103/slot-6"},
		{"add p7 101 --duplicates keep", "add", ab + " 105/slot-5 103/slot-6 101/slot-7"},
		{"dedupe p7", "remove", ab + " 105/slot-5 103/slot-6"},
		{"refresh p7 --count 1 --protect 1", "add remove", a48 + " 104/slot-8 105/slot-5 103/slot-6"},
		{"rotate p7 106 --max-size 4", "add remove", "104/slot-8 105/slot-5 103/slot-6 106/slot-9"},
		{"clear p7", "remove remove remove remove", ""},
		{"delete p7", "delete", ""},
	} {
		t.Log(step.cmd)
		p = f.preview(t, step.cmd, step.ops, step.want)
		f.verify(t, p, "approve "+p.ID, step.want)
		if strings.HasPrefix(step.cmd, "copy ") {
			readOrder(t, f.catalogFixture, "p8", "103/source")
		}
	}
	f.Lock()
	defer f.Unlock()
	t.Log("playlist reads and sends", f.reads, len(f.writes))
}

func TestT48SourcesSmoke(t *testing.T) {
	for _, kind := range []string{"duplicate", "merge"} {
		t.Run(kind, func(t *testing.T) {
			f := (&disposable{pageSize: 2}).editor(t)
			cmd, ops, want := "duplicate p8 --name Gym", "create add", "103/slot-1"
			if kind == "merge" {
				cmd, ops, want = "merge p8 p9 --name Gym", "create add add", "103/slot-1 105/slot-2"
			}
			p := f.preview(t, cmd, ops, want)
			f.verify(t, p, "approve "+p.ID, want)
			readOrder(t, f.catalogFixture, "p8", "103/source")
			if kind == "merge" {
				readOrder(t, f.catalogFixture, "p9", "105/other")
			}
			p = f.preview(t, "delete p7", "delete", "")
			f.verify(t, p, "approve "+p.ID, "")
		})
	}
}

func TestT48MembershipSmoke(t *testing.T) {
	for _, ref := range []string{"track:101", "playlist:p7", "artist:7", "album:7"} {
		t.Run(ref, func(t *testing.T) {
			s := new(favoriteServer)
			f := s.fixture(t)
			check := func(want bool) {
				out, _ := f.run(t, 0, "collection", "check", ref, "--json")
				var result struct{ Data []struct{ Saved *bool } }
				if json.Unmarshal([]byte(out), &result) != nil || len(result.Data) != 1 || result.Data[0].Saved == nil || *result.Data[0].Saved != want {
					t.Fatal(out)
				}
				if ref == "playlist:p7" {
					readOrder(t, f, "p7", "101/e1")
				}
			}
			check(false)
			p := inspectEdit(t, f, "collection save "+ref, "collection", "save")
			if p.Changes[0].Ref != ref {
				t.Fatal(p)
			}
			s.expect(t)
			approveEdit(t, f, p, "approve "+p.ID)
			check(true)
			p = inspectEdit(t, f, "collection remove "+ref, "collection", "unsave")
			if p.Changes[0].Ref != ref {
				t.Fatal(p)
			}
			approveEdit(t, f, p, "approve "+p.ID)
			check(false)
			kind, id, _ := strings.Cut(ref, ":")
			key := kind + "s:" + id
			s.expect(t, "POST "+key, "DELETE "+key)
		})
	}
}
