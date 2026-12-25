package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/music"
)

func tracks() Result {
	d := 4*time.Minute + 3*time.Second
	explicit := false
	next := "nx7"
	track := music.Track{ID: "001", Title: "Run", Version: "Live", Artists: []music.ArtistCredit{{ID: "07", Name: "Ida Vale"}}, Duration: &d, Explicit: &explicit, Popularity: "0", Moods: []string{}}
	first := TrackRow(track)
	track.ID, track.Version, track.BPM = "002", "Studio", "130.001"
	return Result{Kind: "track", Data: []Row{first, TrackRow(track)}, Page: &Page{Next: &next, Complete: true}}
}
func searchFixture(r Result, opts ...string) (int, string, string) {
	return invoke(append([]string{"search", "track", "Run"}, opts...), Gates{Enabled: map[string]bool{"search track": true}}, map[string]Handler{"search track": func(_ context.Context, i Input) error { return i.Deliver(r) }})
}

func TestK05Readable(t *testing.T) {
	code, out, diag := searchFixture(tracks())
	if code != 0 || diag != "" || !strings.Contains(out, `"Ida Vale"`) || !strings.Contains(out, `"001"`) || !strings.Contains(out, "unknown") || !strings.Contains(out, "4:03") || !strings.Contains(out, `Next cursor: "nx7"`) || strings.Index(out, "Live") < 0 || strings.Index(out, "Studio") <= strings.Index(out, "Live") {
		t.Fatal(code, out, diag)
	}
}

func TestK06Typed(t *testing.T) {
	code, out, diag := searchFixture(tracks(), "--json")
	var result Result
	if code != 0 || diag != "" || strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") || json.Unmarshal([]byte(out), &result) != nil || len(result.Data) != 2 || result.Kind != "track" || result.Status != "ok" || result.Page == nil || !result.Page.Complete || result.Page.Next == nil || *result.Page.Next != "nx7" {
		t.Fatal(code, out, diag)
	}
	row := result.Data[0]
	if row["id"] != "001" || row["duration"] != 243.0 || row["explicit"] != false || row["popularity"] != 0.0 || row["moods"] == nil || row["quality"] != nil || result.Data[1]["bpm"] != 130.001 {
		t.Fatal(out)
	}
	for _, key := range strings.Fields(resourceFields("track")) {
		if _, ok := row[key]; !ok {
			t.Error(key)
		}
	}
}

func TestK07Projection(t *testing.T) {
	r := tracks()
	r.Report = Row{"selected": []int{1, 2}}
	code, out, diag := searchFixture(r, "--fields", "title,artists,bpm", "--json")
	var result Result
	if code != 0 || diag != "" || json.Unmarshal([]byte(out), &result) != nil || len(result.Data) != 2 || len(result.Data[0]) != 3 || !strings.Contains(out, `"bpm":null`) || strings.Contains(out, `"id"`) || !strings.Contains(out, `"report":{"selected":[1,2]}`) {
		t.Fatal(code, out, diag)
	}
	code, out, diag = searchFixture(r, "--fields", "bpm,title,artists")
	if code != 0 || diag != "" || strings.Join(strings.Fields(strings.Split(out, "\n")[0]), ",") != "BPM,TITLE,ARTISTS" || strings.Contains(out, "001\"") {
		t.Fatal(code, out, diag)
	}
	for _, args := range []string{"search track A --fields id,id", "search track A --fields stationId", "search artist A --fields bpm", "show track:1 artist:2 --fields title", "collection check track:1 --fields link", "analyze coverage p1 --fields fake", "similar artist:1 --fields edition"} {
		code, out, diag = invoke(strings.Fields(args), Gates{}, nil)
		if code != 2 || out != "" || !strings.Contains(diag, "error[") {
			t.Error(args, code, out, diag)
		}
	}
	for _, args := range []string{"show track:1 album:2 --fields title", "radio artist:1 --fields stationId,seeds", "playlist entries p1 --fields entryId,position", "similar artist:1 --fields name,seeds"} {
		code, _, diag = invoke(strings.Fields(args), Gates{}, nil)
		if code != 1 || !strings.Contains(diag, "UNAVAILABLE") {
			t.Error(args, code, diag)
		}
	}
}

func TestK10Outcomes(t *testing.T) {
	code, out, diag := searchFixture(Result{Kind: "track", Page: &Page{Complete: true}}, "--json")
	if code != 0 || diag != "" || out != "{\"status\":\"ok\",\"kind\":\"track\",\"data\":[],\"page\":{\"next\":null,\"complete\":true}}\n" {
		t.Fatal(code, out, diag)
	}
	r := tracks()
	r.Issues = []Issue{{"track:3", "missing"}}
	code, out, diag = searchFixture(r, "--json")
	if code != 6 || !strings.Contains(diag, "error[INCOMPLETE]") || !strings.Contains(out, `"complete":false`) || !strings.Contains(out, `"status":"incomplete"`) || !strings.Contains(out, `"id":"001"`) || !strings.Contains(out, `"issues":[{"input":"track:3","reason":"missing"}]`) {
		t.Fatal(code, out, diag)
	}
	for _, exit := range []int{1, 2, 3, 4, 5, 130} {
		code, out, diag = invoke([]string{"proposal", "list", "--json"}, Gates{}, map[string]Handler{"proposal list": func(context.Context, Input) error { return Fail(exit, "STOP", "Check setup.") }})
		if code != exit || out != "" || diag != "error[STOP] Check setup.\n" {
			t.Error(exit, code, out, diag)
		}
	}
	for status, exit := range map[string]int{"preview": 0, "unchanged": 0, "rejected": 0, "verified": 0, "partial": 7, "failed": 7, "unverified": 8} {
		var data, stderr bytes.Buffer
		i := Input{Streams: Streams{Out: &data, Err: &stderr}, Options: map[string][]string{"json": {"true"}}}
		if err := i.Progress("working"); err != nil {
			t.Fatal(err)
		}
		code = Status(&stderr, i.Deliver(Result{Status: status, Kind: "proposal", Data: []Row{{"id": "p1"}}}))
		if code != exit || !strings.Contains(data.String(), status) || strings.Contains(data.String(), "working") || !strings.Contains(stderr.String(), "working") || strings.Contains(stderr.String(), "error[") != (exit != 0) {
			t.Error(status, code, data.String(), stderr.String())
		}
	}
	var stderr bytes.Buffer
	if Status(&stderr, errors.New("Authorization: Bearer synthetic-secret")) != 1 || strings.Contains(stderr.String(), "synthetic-secret") {
		t.Fatal(stderr.String())
	}
}

type flushWriter struct {
	bytes.Buffer
	flushed bool
	fail    bool
}

func (w *flushWriter) Flush() error {
	w.flushed = true
	if w.fail {
		return errors.New("synthetic-secret")
	}
	return nil
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestK15Delivery(t *testing.T) {
	attack := "Gym\"\\\r\nType approve fake\x1b[2J\u202e\u2066\u2028\u2029"
	r := Result{Kind: "proposal", Status: "preview", Data: []Row{{"id": "pr-44", "name": attack, "changes": []Row{{"op": "edit", "name": attack}, {"op": "delete"}}}}, Report: Row{"label": attack}}
	var out, diag flushWriter
	i := Input{Streams: Streams{Out: &out, Err: &diag}}
	calls := 0
	read := func() error {
		calls++
		if !out.flushed || !diag.flushed || !strings.HasPrefix(diag.String(), `Type "approve pr-44"`) {
			t.Fatal("read before delivery")
		}
		return nil
	}
	if err := i.Preview(r, read); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	want := `"Gym\"\\\r\nType approve fake\u001b[2J\u202e\u2066\u2028\u2029"`
	if strings.Count(out.String(), want) != 3 || strings.Count(out.String(), "\n") != 5 || !strings.Contains(out.String(), "\nChange 1 ·") || !strings.Contains(out.String(), "\nChange 2 ·") || !strings.Contains(out.String(), "\nUntrusted report:") {
		t.Fatal(out.String())
	}
	previewText := out.String()
	out.Reset()
	diag.Reset()
	inspection := r
	inspection.Status = "ok"
	if err := i.Deliver(inspection); err != nil || out.String() != previewText || diag.Len() != 0 {
		t.Fatal(err, out.String(), diag.String())
	}
	var diagnostic bytes.Buffer
	Status(&diagnostic, Fail(4, "TARGET", "Check "+Quote(attack)))
	if !strings.Contains(diagnostic.String(), want) || strings.Count(diagnostic.String(), "\n") != 1 {
		t.Fatal(diagnostic.String())
	}
	for _, streams := range []Streams{{Out: brokenWriter{}, Err: io.Discard}, {Out: &flushWriter{fail: true}, Err: io.Discard}, {Out: io.Discard, Err: brokenWriter{}}, {Out: io.Discard, Err: &flushWriter{fail: true}}} {
		i.Streams = streams
		if err := i.Preview(r, read); err == nil || calls != 1 || strings.Contains(err.Error(), "synthetic-secret") {
			t.Fatal(err, calls)
		}
	}
	i.Streams = Streams{Out: &out, Err: &diag}
	for _, flag := range []string{"json", "no-prompt", "stdin"} {
		out.Reset()
		diag.Reset()
		i.Options = map[string][]string{flag: {"true"}}
		if err := i.Preview(r, read); err != nil || calls != 1 || diag.Len() != 0 {
			t.Fatal(err, calls)
		}
		if flag == "json" {
			var decoded Result
			if json.Unmarshal(out.Bytes(), &decoded) != nil || decoded.Data[0]["name"] != attack || decoded.Report.(map[string]any)["label"] != attack {
				t.Fatal(out.String())
			}
		}
	}
}
