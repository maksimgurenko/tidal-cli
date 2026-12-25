package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func pipeTracks(raw string) ([]string, json.RawMessage, error) {
	in := Input{Path: "playlist add", Options: map[string][]string{"stdin": {"true"}}, Streams: Streams{In: strings.NewReader(raw)}}
	return in.TrackInputs()
}

func TestK08TrackProducers(t *testing.T) {
	for producer, extra := range map[string]string{
		"search": "", "collection list": `,"title":"Run"`, "show": `,"input":"101","resolved":true,"reason":null`,
		"album tracks": `,"album":"Live"`, "radio": `,"stationId":"x","seeds":["track:8"]`, "mix tracks": `,"mixId":"m"`,
		"similar": `,"seeds":["track:7"]`, "recommend": `,"seeds":["track:7","track:8"]`,
	} {
		raw := `{"kind":"track","status":"ok","data":[{"id":"101"` + extra + `},{"id":"102"},{"id":"101"}],"page":{"complete":true,"next":"opaque"}}`
		ids, report, err := pipeTracks(raw)
		if err != nil || report != nil || !slices.Equal(ids, []string{"101", "102", "101"}) {
			t.Fatal(producer, err, ids)
		}
	}
	ids, report, err := pipeTracks(selectionExample)
	if err != nil || report == nil || !slices.Equal(ids, []string{"101"}) {
		t.Fatal(err, ids)
	}
}

func TestK08InvalidTrackPipes(t *testing.T) {
	invalid := []string{"", "101 102", selectionExample + selectionExample, selectionExample + "\napprove fake", `{"status":"ok","kind":"track","data":[]}`}
	for _, kind := range strings.Fields("entry artist album playlist resource suggestion mix membership session proposal tempo") {
		invalid = append(invalid, strings.Replace(selectionExample, `"track"`, `"`+kind+`"`, 1))
	}
	for _, change := range [][2]string{
		{`"ok"`, `"incomplete"`}, {`"101"`, `101`}, {`"101"`, `""`}, {`"id"`, `"ID"`}, {`"101"`, `"101","id":"102"`},
		{`"report":`, `"page":{"complete":false,"next":null},"report":`}, {`"report":`, `"report":null,"other":`},
		{`"seed":null`, `"seed":true`}, {`"entryId":"e1",`, ""}, {`"sourceIndex":1`, `"sourceIndex":2`}, {`"position":1`, `"position":0`},
		{`"complete":true`, `"complete":false`}, {`"clean":false,`, ""}, {`"duration":300`, `"duration":"300"`}, {`"examined":1`, `"examined":1.5`},
		{`"section":1`, `"section":2`}, {`"selected":1`, `"selected":0`}, {`"selected":1`, `"selected":2`},
		{`"gap":60`, `"gap":-1`}, {`"partialDuration":false`, `"partialDuration":null`}, {`"bpmMax":null,`, ""},
		{`"unknownBpm":0,`, ""}, {`"adjacent":[]`, `"adjacent":null`}, {`"adjacent":[]`, `"adjacent":[{"left":1,"right":2,"artistIds":["7"]}]`},
	} {
		invalid = append(invalid, strings.Replace(selectionExample, change[0], change[1], 1))
	}
	for _, raw := range invalid {
		if _, _, err := pipeTracks(raw); err == nil || err.(*Failure).Exit != 2 {
			t.Fatal(raw, err)
		}
	}
}
