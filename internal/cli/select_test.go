package cli

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/selection"
)

const selectionExample = `{"status":"ok","kind":"track","data":[{"id":"101"}],"report":{"sources":[{"source":"playlist:p4","excluded":false,"examined":1,"complete":true}],"constraints":{"duplicates":"skip","duration":300,"clean":false,"space-artists":false},"selected":[{"section":1,"origins":[{"sourceIndex":1,"position":1,"entryId":"e1","seed":null}]}],"sections":[{"label":null,"bpmMin":null,"bpmMax":null,"target":300,"achieved":240,"partialDuration":false,"gap":60,"excess":0,"selected":1,"excluded":{"duplicate":0,"excludedSource":0,"unavailable":0,"unknownAvailability":0,"unknownDuration":0,"unknownBpm":0,"outsideBpm":0,"key":0,"scale":0,"year":0,"maxPopularity":0,"clean":0,"excludeArtist":0,"maxPerArtist":0}}],"adjacent":[]}}`

func TestT18JSONExample(t *testing.T) {
	var out bytes.Buffer
	in := Input{Path: "select", Options: map[string][]string{"fields": {"id"}, "duration": {"5m"}, "json": {"true"}}, Streams: Streams{Out: &out}}
	d := 4 * time.Minute
	rules, err := in.SelectionRules()
	if err != nil {
		t.Fatal(err)
	}
	result := library.SelectionResult{Sources: []library.SourceCoverage{{SelectionSource: library.SelectionSource{Source: "playlist:p4"}, Examined: 1, Complete: true}}}
	result.Selection, err = selection.Build([]selection.Candidate{{Track: music.Track{ID: "101", Duration: &d, Availability: music.Available}, Origins: []selection.Origin{{SourceIndex: 1, Position: 1, EntryID: "e1"}}}}, rules)
	r, err := in.SelectionResult(result, err)
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Deliver(r); err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal(out.Bytes(), &got) != nil || json.Unmarshal([]byte(selectionExample), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(out.String())
	}
	delete(in.Options, "json")
	out.Reset()
	if err := in.Deliver(r); err != nil || !strings.Contains(out.String(), "1 selected · 4:00 of 5:00 · short by 1:00") {
		t.Fatal(err, out.String())
	}
}
