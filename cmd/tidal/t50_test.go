package main

import (
	"encoding/hex"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/cli"
)

// G03 G15 E01 J01-J03 J09 K08. Capture once and qualify those exact bytes
// before allowing the preview subprocess to read them.
func TestT50SavedWorkoutSmoke(t *testing.T) {
	for _, sample := range []string{"short", "lost", "full"} {
		t.Run(sample, func(t *testing.T) {
			start := time.Now()
			base := sample
			if sample == "lost" {
				base = "full"
			}
			f := newGym(t, base)
			checkEditGrants(t, f.catalogFixture, "new")
			input, _ := f.run(t, 0, strings.Fields(gymRules+" --save-rules Gym --fields id --json")...)
			selection := gymResult(t, []byte(input), "ok")
			ids := strings.Fields(gymOrder)
			checkGymSelection(t, f, selection, ids)
			exact := checkWorkoutCoverage(t, f, selection)
			if exact != (base == "full") {
				t.Fatal("unexpected coverage")
			}
			if !exact {
				out, _ := f.run(t, 0, "proposal", "list", "--json")
				if len(gymResult(t, []byte(out), "ok").Data) != 0 {
					t.Fatal(out)
				}
				f.checkWorkoutWrites(t, 0)
				t.Log("blocked before preview", time.Since(start))
				return
			}
			t.Log("qualified", time.Since(start))
			cmd := fixtureCommand(t, f.profile, f.server, f.now, strings.Fields(gymCreate)...)
			cmd.Stdin = strings.NewReader(input)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatal(err, string(out))
			}
			preview := gymResult(t, out, "preview")
			checkGymPreview(t, f, preview.Data[0], ids)
			if !reflect.DeepEqual(preview.Report, selection.Report) || selection.Report.(map[string]any)["constraints"].(map[string]any)["duplicates"] != "skip" {
				t.Fatal(preview.Report)
			}
			id := f.reviewWorkout(t, preview, 0)
			t.Log("reviewed save", id, time.Since(start))
			f.mu.Lock()
			f.trace = nil
			f.lost = sample == "lost"
			f.verifying = true
			f.mu.Unlock()
			// The simulated operator explicitly accepts only the reviewed full ID.
			if sample == "lost" {
				out, _ := writeChild(t, f.catalogFixture, "", 8, "proposal approve "+id+" --json")
				uncertain := gymResult(t, []byte(out), "unverified").Data[0]
				shown, _ := f.run(t, 0, "proposal", "show", id, "--json")
				inspected := gymResult(t, []byte(shown), "ok").Data[0]
				for _, r := range []cli.Row{uncertain, inspected} {
					if r["id"] != id || !reflect.DeepEqual(r["unverified"], []any{1.0}) || len(r["pending"].([]any)) != len(ids) {
						t.Fatal(r)
					}
				}
				f.mu.Lock()
				defer f.mu.Unlock()
				checkGymTrace(t, f, ids, false)
				t.Log("uncertain creation inspected, stopped", time.Since(start))
				return
			}
			applied, _ := f.run(t, 0, "proposal", "approve", id, "--json")
			row := gymResult(t, []byte(applied), "verified").Data[0]
			var verified []any
			for i := range len(ids) + 1 {
				verified = append(verified, float64(i+1))
			}
			if row["id"] != id || !reflect.DeepEqual(row["verified"], verified) || !reflect.DeepEqual(row["created"], map[string]any{"id": "p10", "link": "https://tidal.com/playlist/p10"}) {
				t.Fatal(row)
			}
			func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				checkGymTrace(t, f, ids, false)
				f.verifying = false
			}()
			before := f.checkSavedWorkout(t, ids, selection.Report.(map[string]any)["selected"].([]any))
			t.Log("verified p10", time.Since(start))
			cleanup, _ := f.run(t, 0, "playlist", "delete", "p10", "--json")
			deletion := gymResult(t, []byte(cleanup), "preview")
			d := deletion.Data[0]
			snapshot := maps.Clone(preview.Data[0]["after"].(map[string]any))
			snapshot["id"], snapshot["entries"] = "p10", before
			if d["target"] != "p10" || d["after"] != nil || !reflect.DeepEqual(d["before"], snapshot) || !reflect.DeepEqual(d["changes"], []any{map[string]any{"op": "delete"}}) {
				t.Fatal(d)
			}
			cleanupID := f.reviewWorkout(t, deletion, 2)
			if cleanupID == id {
				t.Fatal("reused decision")
			}
			t.Log("reviewed cleanup", cleanupID, time.Since(start))
			deleted, _ := f.run(t, 0, "proposal", "approve", cleanupID, "--json")
			result := gymResult(t, []byte(deleted), "verified").Data[0]
			if result["id"] != cleanupID || !reflect.DeepEqual(result["verified"], []any{1.0}) {
				t.Fatal(result)
			}
			if len(f.page(t, "playlist", "playlist", "list", "--scope", "owned", "--all").Data) != 0 {
				t.Fatal("cleanup failed")
			}
			f.checkWorkoutWrites(t, 3)
			t.Log("verified cleanup", time.Since(start))
		})
	}
}

func (f *gymFixture) reviewWorkout(t *testing.T, p cli.Result, writes int) string {
	t.Helper()
	row := p.Data[0]
	id := row["id"].(string)
	if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || len(p.Data) != 1 || row["accountId"] != "u1" || row["state"] != "pending" {
		t.Fatal(row)
	}
	out, _ := f.run(t, 0, "proposal", "show", id, "--json")
	shown := gymResult(t, []byte(out), "ok")
	if !reflect.DeepEqual(p.Report, shown.Report) || !reflect.DeepEqual(p.Data, shown.Data) {
		t.Fatal("review changed", out)
	}
	f.checkWorkoutWrites(t, writes)
	return id
}

func (f *gymFixture) checkWorkoutWrites(t *testing.T, n int) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.writes) != n {
		t.Fatal(f.writes)
	}
}

func (f *gymFixture) checkSavedWorkout(t *testing.T, ids []string, selected []any) []any {
	t.Helper()
	meta, _ := f.run(t, 0, "show", "playlist:p10", "--fields", "id,name,description,visibility,ownerId", "--json")
	if !reflect.DeepEqual(gymResult(t, []byte(meta), "ok").Data, []cli.Row{{"id": "p10", "name": "Gym", "description": "Intervals", "visibility": "UNLISTED", "ownerId": "u1"}}) {
		t.Fatal(meta)
	}
	entries := f.page(t, "entry", "playlist", "entries", "p10", "--all", "--fields", "position,id,entryId,duration")
	if len(entries.Data) != len(ids) {
		t.Fatal(entries)
	}
	var totals [3]float64
	var before []any
	for i, e := range entries.Data {
		entry := fmt.Sprint("e", i+1)
		if e["id"] != ids[i] || e["position"] != float64(i+1) || e["entryId"] != entry {
			t.Fatal(e)
		}
		section := selected[i].(map[string]any)["section"].(float64)
		totals[int(section)-1] += e["duration"].(float64)
		before = append(before, map[string]any{"position": e["position"], "type": "track", "id": ids[i], "entryId": entry, "addition": nil})
	}
	if totals != [3]float64{600, 2400, 600} {
		t.Fatal(totals)
	}
	t.Log("saved seconds", totals)
	return before
}
