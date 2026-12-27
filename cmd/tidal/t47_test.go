package main

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tidal-cli/internal/cli"
)

// G03 G09 G13 G14 G15 G16 G18. The simulated operator requests only a
// local rule save. A successful select exit alone cannot qualify a workout.
func TestT47CoverageSmoke(t *testing.T) {
	for _, sample := range []string{"full", "short", "excess", "limit"} {
		t.Run(sample, func(t *testing.T) {
			base := "full"
			if sample == "short" {
				base = sample
			}
			f := newGym(t, base)
			t.Cleanup(func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				if len(f.writes) != 0 {
					t.Error("unexpected mutation")
				}
			})
			name := "Coverage-" + sample
			exit := 0
			f.mu.Lock()
			switch sample {
			case "excess":
				f.tracks["308"] = gymTrack{"Long", "5", 138, 6}
			case "limit":
				// Many equivalent workout subsets, none exactly 40 minutes.
				for i := range 28 {
					id := fmt.Sprint(600 + i)
					f.tracks[id] = gymTrack{id, id, 138, 3}
					f.sources[0] = append(f.sources[0], id)
				}
				for _, id := range strings.Fields("301 302 303 304 305 306 307 308") {
					a := f.tracks[id]
					a.minutes = 3
					f.tracks[id] = a
				}
				exit = 1
			}
			f.mu.Unlock()
			start := time.Now()
			out, diag := f.run(t, exit, strings.Fields(gymRules+" --save-rules "+name+" --fields id --json")...)
			t.Logf("select %s elapsed %v, exit %d", name, time.Since(start), exit)
			noDisclosure(t, out+diag)
			if exit == 1 {
				if out != "" || !strings.Contains(diag, "SELECTION_LIMIT") {
					t.Fatal("expected limit without selection")
				}
				f.run(t, 4, "select", "--rules", name, "--json")
				return
			}
			result := gymResult(t, []byte(out), "ok")
			if sample != "excess" {
				checkGymSelection(t, f, result, strings.Fields(gymOrder))
			}
			if exact := checkWorkoutCoverage(t, f, result); exact != (sample == "full") {
				t.Fatalf("unexpected workout qualification %v", exact)
			}
			if sample == "full" {
				// A fresh run cannot inherit the previous pass.
				f.mu.Lock()
				f.tracks["308"] = gymTrack{"Brief", "5", 138, 1}
				f.mu.Unlock()
				again, _ := f.run(t, 0, "select", "--rules", name, "--fields", "id", "--json")
				if checkWorkoutCoverage(t, f, gymResult(t, []byte(again), "ok")) {
					t.Fatal("short rerun passed")
				}
			}
		})
	}
}

// Recount using a separate catalog read of all distinct candidates, including
// both rejects. On these fixtures the tempo bands are disjoint in practice.
func checkWorkoutCoverage(t *testing.T, f *gymFixture, result cli.Result) bool {
	t.Helper()
	ids := strings.Fields(gymOrder + " 501 502")
	args := []string{"show", "--fields", "id,bpm,key,duration,explicit,artistIds,region,availability", "--json"}
	for _, id := range ids {
		args = append(args, "track:"+id)
	}
	out, _ := f.run(t, 0, args...)
	catalog := gymResult(t, []byte(out), "ok")
	if len(catalog.Data) != 14 || len(result.Data) != 12 {
		t.Fatal("unexpected coverage")
	}
	report := result.Report.(map[string]any)
	sources := report["sources"].([]any)
	if len(sources) != 4 {
		t.Fatal(sources)
	}
	for i, n := range []float64{4, 6, 3, 3} {
		s := sources[i].(map[string]any)
		if s["complete"] != true || s["examined"] != n {
			t.Fatal(s)
		}
	}
	credits := map[string]int{}
	var seconds [3]float64
	for i, row := range catalog.Data {
		id := ids[i]
		if row["id"] != id || row["region"] != "MX" || row["availability"] != "available" || row["explicit"] != false || row["key"] != "C" || row["duration"] == nil {
			t.Fatal(row)
		}
		if id == "501" || id == "502" {
			if id == "501" && row["bpm"] != nil || id == "502" && row["bpm"] != 150.0 {
				t.Fatal(row)
			}
			continue
		}
		if result.Data[i]["id"] != id {
			t.Fatal(id, row)
		}
		for _, artist := range row["artistIds"].([]any) {
			credit := artist.(string)
			credits[credit]++
			if credits[credit] > 2 {
				t.Fatal("artist cap exceeded")
			}
		}
		bpm := row["bpm"].(float64)
		section := -1
		switch {
		case bpm >= 100 && bpm <= 115:
			section = 0
		case bpm >= 130 && bpm <= 145:
			section = 1
		case bpm >= 90 && bpm <= 105:
			section = 2
		}
		if section < 0 || report["selected"].([]any)[i].(map[string]any)["section"] != float64(section+1) {
			t.Fatal("wrong section", id)
		}
		seconds[section] += row["duration"].(float64)
	}
	if !maps.Equal(credits, map[string]int{"1": 2, "2": 2, "3": 2, "4": 2, "5": 2, "6": 2}) {
		t.Fatal(credits)
	}
	for i, target := range []float64{600, 2400, 600} {
		s := report["sections"].([]any)[i].(map[string]any)
		delta := seconds[i] - target
		if s["target"] != target || s["achieved"] != seconds[i] || s["gap"] != max(0, -delta) || s["excess"] != max(0, delta) || s["partialDuration"] != false {
			t.Fatal(s)
		}
	}
	t.Log("qualifying and selected seconds", seconds)
	return seconds == [3]float64{600, 2400, 600}
}

func TestT47SecondSeedRateLimit(t *testing.T) {
	api := selectionAPI(t)
	var requests, pages atomic.Int32
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v2/tracks/102/relationships/similarTracks" {
			api(w, r)
			return
		}
		page := pages.Add(1)
		cursors := r.URL.Query()["page[cursor]"]
		if r.Method != http.MethodGet || page > 2 || (page == 1 && len(cursors) != 0) || (page == 2 && (len(cursors) != 1 || cursors[0] != "two")) {
			t.Error("unexpected second seed request", page, cursors)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if page == 1 {
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"106"}],"links":{"next":"?page[cursor]=two"}}`)
			return
		}
		w.Header().Set("Retry-After", "4")
		w.WriteHeader(http.StatusTooManyRequests)
	}, "collection.read")
	result, text := directoryRun(t, rt, 6, strings.Fields(gymRules+" --save-rules Limited --json")...)
	if result.Status != "incomplete" || len(result.Data) != 0 || !strings.Contains(text, "RATE_LIMIT") || !strings.Contains(text, "at least 4 seconds") {
		t.Fatal("expected incomplete selection and manual retry guidance")
	}
	report := result.Report.(map[string]any)
	sources := report["sources"].([]any)
	if len(sources) != 4 {
		t.Fatal("expected four sources", sources)
	}
	last := sources[3].(map[string]any)
	if last["source"] != "similar:102" || last["complete"] != false || last["examined"] != 1.0 || len(report["sections"].([]any)) != 0 {
		t.Fatal("expected partial second seed and no allocation", report)
	}
	directoryRun(t, rt, 4, "select", "--rules", "Limited", "--json")
	if requests.Load() != 7 || pages.Load() != 2 {
		t.Fatal("unexpected source requests or second seed retry", requests.Load(), pages.Load())
	}
}

func TestT47MissingTempo(t *testing.T) {
	f := newGym(t, "full")
	f.mu.Lock()
	f.sources[0] = nil
	for id, track := range f.tracks {
		track.bpm = 0
		f.tracks[id] = track
	}
	f.mu.Unlock()
	out, diag := f.run(t, 0, strings.Fields(gymRules+" --fields id --json")...)
	noDisclosure(t, out+diag)
	result := gymResult(t, []byte(out), "ok")
	report := result.Report.(map[string]any)
	sources := report["sources"].([]any)
	sections := report["sections"].([]any)
	if len(sources) != 4 || len(sections) != 3 || len(report["selected"].([]any)) != 0 {
		t.Fatal(report)
	}
	for i, n := range []float64{0, 6, 3, 3} {
		source := sources[i].(map[string]any)
		if source["complete"] != true || source["examined"] != n {
			t.Fatal(source)
		}
	}
	for i, target := range []float64{600, 2400, 600} {
		section := sections[i].(map[string]any)
		excluded := section["excluded"].(map[string]any)
		if excluded["unknownBpm"] != 12.0 || section["selected"] != 0.0 || section["achieved"] != 0.0 || section["gap"] != target || section["target"] != target || section["excess"] != 0.0 {
			t.Fatal(section)
		}
	}
	if len(result.Data) != 0 {
		t.Fatal("selected tracks without BPM")
	}
}
