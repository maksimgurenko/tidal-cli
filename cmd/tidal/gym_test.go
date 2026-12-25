package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
)

func gymResult(t *testing.T, b []byte, status string) cli.Result {
	t.Helper()
	noDisclosure(t, string(b))
	var r cli.Result
	if json.Unmarshal(b, &r) != nil || r.Status != status {
		t.Fatal(status, string(b))
	}
	return r
}

// Capture the same bytes the consumer reads. Each side has its own stderr.
func gymPipe(t *testing.T, f catalogFixture, selectArgs, createArgs string, exit int) (cli.Result, []byte) {
	t.Helper()
	a := fixtureCommand(t, f.profile, f.server, f.now, strings.Fields(selectArgs+" --fields id --json")...)
	b := fixtureCommand(t, f.profile, f.server, f.now, strings.Fields(createArgs)...)
	rd, err := a.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var input, da, db bytes.Buffer
	a.Stderr, b.Stderr = &da, &db
	b.Stdin = io.TeeReader(rd, &input)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	out, err := b.Output()
	rd.Close()
	srcErr := a.Wait()
	noDisclosure(t, da.String()+db.String()+string(out))
	if exit != 0 {
		if a.ProcessState.ExitCode() != exit || b.ProcessState.ExitCode() != 2 || !strings.Contains(da.String(), "error[") || !strings.Contains(db.String(), "error[") || len(out) != 0 {
			t.Fatal(srcErr, err, da.String(), db.String(), string(out))
		}
		if exit == 6 {
			return gymResult(t, input.Bytes(), "incomplete"), nil
		}
		if input.Len() != 0 || !strings.Contains(da.String(), "SELECTION_LIMIT") {
			t.Fatal(input.String(), da.String())
		}
		return cli.Result{}, nil
	}
	if err != nil || srcErr != nil || da.Len()+db.Len() != 0 {
		t.Fatal(srcErr, err, da.String(), db.String())
	}
	return gymResult(t, input.Bytes(), "ok"), out
}

// A06 C11 D08 G03 G13 G14 G15 E01 J01 J02 J03 K08 K09
func TestT43Gym(t *testing.T) {
	for _, sample := range []string{"full", "short", "small", "keep", "lost"} {
		t.Run(sample, func(t *testing.T) {
			f := newGym(t, sample)
			hits := f.page(t, "playlist", "search", "playlist", "gym techno", "--all", "--fields", "id,name,ownerId,entryCount")
			if !reflect.DeepEqual(hits.Data, []cli.Row{{"id": "p4", "name": "Gym Techno", "ownerId": "coach", "entryCount": float64(len(f.sources[1]))}}) {
				t.Fatal(hits)
			}
			entries := f.page(t, "entry", "playlist", "entries", "https://tidal.com/playlist/p4", "--all", "--fields", "position,id,title,bpm")
			if len(entries.Data) != len(f.sources[1]) {
				t.Fatal(entries)
			}
			for i, id := range f.sources[1] {
				var bpm any
				if f.tracks[id].bpm > 0 {
					bpm = f.tracks[id].bpm
				}
				if !reflect.DeepEqual(entries.Data[i], cli.Row{"position": float64(i + 1), "id": id, "title": f.tracks[id].title, "bpm": bpm}) {
					t.Fatal(entries.Data)
				}
			}
			selectArgs, createArgs := gymSmall, gymCreate
			ids := strings.Fields("105 101 106")
			if sample == "full" || sample == "short" {
				rec := f.page(t, "track", "recommend", "track:101", "track:102", "--all", "--fields", "id,seeds")
				if len(rec.Data) != 5 || !reflect.DeepEqual(rec.Data[0], cli.Row{"id": "305", "seeds": []any{"track:101", "track:102"}}) {
					t.Fatal(rec.Data)
				}
				f.mu.Lock()
				slices.Reverse(f.sources[0])
				f.mu.Unlock()
				saved, _ := f.run(t, 0, strings.Fields(gymRules+" --save-rules Gym --json")...)
				initial := gymResult(t, []byte(saved), "ok")
				if initial.Data[2]["id"] != "302" {
					t.Fatal(initial.Data)
				}
				f.mu.Lock()
				slices.Reverse(f.sources[0])
				f.mu.Unlock()
				selectArgs = "select --rules Gym"
				ids = strings.Fields(gymOrder)
			} else if sample == "keep" {
				selectArgs += " --duplicates keep"
				createArgs += " --duplicates keep"
				ids = strings.Fields("105 101 101 106")
			}
			selection, preview := gymPipe(t, f.catalogFixture, selectArgs, createArgs, 0)
			checkGymSelection(t, f, selection, ids)
			pending := gymResult(t, preview, "preview")
			row := pending.Data[0]
			checkGymPreview(t, f, row, ids)
			id := row["id"].(string)
			shown, _ := f.run(t, 0, "proposal", "show", id, "--json")
			var inspected cli.Result
			if json.Unmarshal([]byte(shown), &inspected) != nil || !reflect.DeepEqual(selection.Report, pending.Report) ||
				!reflect.DeepEqual(inspected.Report, pending.Report) || !reflect.DeepEqual(inspected.Data, pending.Data) {
				t.Fatal("changed report or frozen rows", shown)
			}
			f.mu.Lock()
			if len(f.writes) > 0 {
				f.mu.Unlock()
				t.Fatal("mutation before approval")
			}
			for _, s := range f.sources {
				slices.Reverse(s)
			}
			f.trace = nil
			f.verifying = true
			f.mu.Unlock()
			if sample == "lost" {
				for _, op := range []string{"approve", "retry"} {
					cmd := fixtureCommand(t, f.profile, f.server, f.now, "proposal", op, id, "--json")
					var diag bytes.Buffer
					cmd.Stderr = &diag
					b, err := cmd.Output()
					if err == nil || cmd.ProcessState.ExitCode() != 8 || !strings.Contains(diag.String(), "--scope owned") {
						t.Fatal(err, diag.String())
					}
					r := gymResult(t, b, "unverified")
					if !reflect.DeepEqual(r.Data[0]["unverified"], []any{1.0}) || !reflect.DeepEqual(r.Data[0]["pending"], []any{2.0, 3.0, 4.0}) {
						t.Fatal(r)
					}
					f.run(t, 0, "proposal", "show", id)
				}
			} else {
				out, _ := f.run(t, 0, "proposal", "approve", id, "--json")
				r := gymResult(t, []byte(out), "verified")
				var verified []any
				for i := range len(ids) + 1 {
					verified = append(verified, float64(i+1))
				}
				if r.Data[0]["id"] != id || !reflect.DeepEqual(r.Data[0]["verified"], verified) || !reflect.DeepEqual(r.Data[0]["created"], map[string]any{"id": "p10", "link": "https://tidal.com/playlist/p10"}) {
					t.Fatal(r.Data)
				}
				f.run(t, 4, "proposal", "approve", id, "--json")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			checkGymTrace(t, f, ids, sample == "keep")
		})
	}
}

func checkGymSelection(t *testing.T, f *gymFixture, r cli.Result, ids []string) {
	t.Helper()
	if r.Kind != "track" || len(r.Data) != len(ids) {
		t.Fatal(r)
	}
	for i, id := range ids {
		if !reflect.DeepEqual(r.Data[i], cli.Row{"id": id}) {
			t.Fatal(r.Data)
		}
	}
	report := r.Report.(map[string]any)
	sources := report["sources"].([]any)
	selected := report["selected"].([]any)
	constraints := report["constraints"].(map[string]any)
	sections := report["sections"].([]any)
	names := []string{"favorites", "playlist:p4", "similar:101", "similar:102"}
	pools := f.sources
	type section struct {
		label                           any
		target, seconds, count, outside int
	}
	want := []section{{"warm", 600, 600, 2, 13}, {"workout", 2400, 2100 + 60*f.tracks["308"].minutes, 8, 5}, {"cool", 600, 600, 2, 13}}
	if f.sample != "full" && f.sample != "short" {
		names, pools = names[1:2], pools[1:2]
		want = []section{{nil, 960, 240 * len(ids), len(ids), 2}}
	} else if constraints["clean"] != true || constraints["max-per-artist"] != 2.0 {
		t.Fatal(constraints)
	}
	if len(sources) != len(names) || len(selected) != len(ids) || len(sections) != len(want) {
		t.Fatal(report)
	}
	origins := map[string][]any{}
	for i, name := range names {
		if !reflect.DeepEqual(sources[i], map[string]any{"source": name, "complete": true, "excluded": false, "examined": float64(len(pools[i]))}) {
			t.Fatal(sources)
		}
		for j, id := range pools[i] {
			var entry, seed any
			if name == "playlist:p4" {
				entry = fmt.Sprint("e", j+1)
			}
			if strings.HasPrefix(name, "similar:") {
				seed = strings.TrimPrefix(name, "similar:")
			}
			origins[id] = append(origins[id], map[string]any{"sourceIndex": float64(i + 1), "position": float64(j + 1), "entryId": entry, "seed": seed})
		}
	}
	offset := 0
	for i, s := range want {
		actual := sections[i].(map[string]any)
		excluded := actual["excluded"].(map[string]any)
		if actual["label"] != s.label || actual["target"] != float64(s.target) ||
			actual["achieved"] != float64(s.seconds) || actual["gap"] != float64(s.target-s.seconds) ||
			actual["excess"] != 0.0 || actual["partialDuration"] != false || actual["selected"] != float64(s.count) ||
			excluded["unknownBpm"] != 1.0 || excluded["outsideBpm"] != float64(s.outside) {
			t.Fatal(actual)
		}
		for _, id := range ids[offset : offset+s.count] {
			expected := origins[id]
			if f.sample == "keep" {
				origins[id] = expected[1:]
				expected = expected[:1]
			}
			if !reflect.DeepEqual(selected[offset], map[string]any{"section": float64(i + 1), "origins": expected}) {
				t.Fatal(id, selected[offset], expected)
			}
			offset++
		}
	}
}

func TestT43Blocked(t *testing.T) {
	for _, tc := range []struct {
		args string
		exit int
	}{{"album:missing", 6}, {"album:many --space-artists", 1}} {
		t.Run(fmt.Sprint(tc.exit), func(t *testing.T) {
			rt := personalFixture(t, selectionAPI(t), "playlists.read", "playlists.write")
			f := catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
			gymPipe(t, f, "select --from "+tc.args+" --save-rules Gym", gymCreate, tc.exit)
			f.run(t, 4, "select", "--rules", "Gym", "--json")
			out, _ := f.run(t, 0, "proposal", "list", "--json")
			if len(gymResult(t, []byte(out), "ok").Data) != 0 {
				t.Fatal(out)
			}
		})
	}
}

func checkGymPreview(t *testing.T, f *gymFixture, row cli.Row, ids []string) {
	t.Helper()
	if len(row["id"].(string)) != 64 || row["accountId"] != "u1" || row["target"] != "new" || row["state"] != "pending" || row["before"] != nil || len(row["skipped"].([]any)) != 0 {
		t.Fatal(row)
	}
	changes := []any{map[string]any{"op": "create", "request": 1.0, "name": "Gym", "description": "Intervals", "visibility": "UNLISTED"}}
	var entries []any
	duration := 0
	for i, id := range ids {
		changes = append(changes, map[string]any{"op": "add", "request": 2.0, "ref": "track:" + id, "beforeEntryId": nil})
		entries = append(entries, map[string]any{"position": float64(i + 1), "type": "track", "id": id, "entryId": nil, "addition": float64(i + 2)})
		duration += 60 * f.tracks[id].minutes
	}
	after := map[string]any{"id": nil, "name": "Gym", "description": "Intervals", "visibility": "UNLISTED", "entryCount": float64(len(ids)), "trackCount": float64(len(ids)), "duration": float64(duration), "partialDuration": false, "entries": entries}
	if !reflect.DeepEqual(row["changes"], changes) || !reflect.DeepEqual(row["after"], after) {
		t.Fatal(row)
	}
}

// Only preflight, dispatch and verification may read the catalog after review.
func checkGymTrace(t *testing.T, f *gymFixture, ids []string, keep bool) {
	t.Helper()
	var checks, links []string
	for _, id := range ids {
		get := "GET /v2/tracks/" + id
		if !slices.Contains(checks, get) {
			checks = append(checks, get, get)
		}
		links = append(links, fmt.Sprintf(`{"id":%q,"type":"tracks"}`, id))
	}
	trace := append(slices.Clone(checks), "POST /v2/playlists")
	writes := []string{`{"data":{"attributes":{"accessType":"UNLISTED","description":"Intervals","name":"Gym"},"type":"playlists"}}`}
	if !f.lost {
		for range 4 {
			trace = append(trace, "GET "+gymList, "GET "+gymItems)
		}
		trace = append(trace, checks...)
		trace = append(trace, "POST "+gymItems)
		for range 2 {
			trace = append(trace, "GET "+gymList, "GET "+gymItems, "GET "+gymItems+" two")
		}
		policy := "FAIL"
		if keep {
			policy = "ADD"
		}
		writes = append(writes, fmt.Sprintf(`{"data":[%s],"meta":{"onDuplicates":%q}}`, strings.Join(links, ","), policy))
		if !slices.Equal(f.saved, ids) {
			t.Fatal(f.saved)
		}
	}
	if !slices.Equal(f.trace, trace) || !slices.Equal(f.writes, writes) {
		t.Fatal(f.trace, f.writes)
	}
}
