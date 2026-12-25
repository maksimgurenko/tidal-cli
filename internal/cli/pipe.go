package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"
)

// TrackInputs consumes create, add or rotate inputs before opening the profile.
// Only data supplies identities. The report travels separately for inspection.
func (in Input) TrackInputs() ([]string, json.RawMessage, error) {
	if !in.Has("stdin") {
		var ids []string
		for _, arg := range in.Args[1:] {
			track, _ := ParseRef(arg, "track")
			ids = append(ids, track.ID)
		}
		return ids, nil, nil
	}
	bad := in.syntax("INVALID_STDIN", "Supply one complete JSON track result with nonempty IDs.")
	raw, err := io.ReadAll(in.Streams.In)
	if err != nil || !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, nil, bad
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, ok := pipeValue(dec)
	doc, _ := v.(map[string]any)
	rows, _ := doc["data"].([]any)
	if !ok || doc["status"] != "ok" || doc["kind"] != "track" || len(rows) == 0 {
		return nil, nil, bad
	}
	if v, found := doc["issues"]; found {
		if issues, ok := v.([]any); !ok || len(issues) > 0 {
			return nil, nil, bad
		}
	}
	if v, found := doc["page"]; found {
		page, _ := v.(map[string]any)
		if page["complete"] != true || !nullable(page, "next", pipeString) {
			return nil, nil, bad
		}
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		fields, _ := row.(map[string]any)
		id, _ := fields["id"].(string)
		if !validID(id) {
			return nil, nil, bad
		}
		ids[i] = id
	}
	var report json.RawMessage
	if v, present := doc["report"]; present {
		r, _ := v.(map[string]any)
		if !validReport(r, len(ids)) {
			return nil, nil, in.syntax("INVALID_STDIN", "Supply a selection report aligned with the track rows.")
		}
		report, err = json.Marshal(r)
		if err != nil {
			return nil, nil, bad
		}
	}
	return ids, report, nil
}

// The document has passed json.Valid. Reject duplicate keys at every depth
// instead of letting a later id, status or report silently replace the first.
func pipeValue(d *json.Decoder) (any, bool) {
	tok, err := d.Token()
	if err != nil {
		return nil, false
	}
	switch tok {
	case json.Delim('{'):
		obj := map[string]any{}
		for d.More() {
			key, err := d.Token()
			name, ok := key.(string)
			if _, dup := obj[name]; err != nil || !ok || dup {
				return nil, false
			}
			value, ok := pipeValue(d)
			if !ok {
				return nil, false
			}
			obj[name] = value
		}
		_, err = d.Token()
		return obj, err == nil
	case json.Delim('['):
		list := []any{}
		for d.More() {
			v, ok := pipeValue(d)
			if !ok {
				return nil, false
			}
			list = append(list, v)
		}
		_, err = d.Token()
		return list, err == nil
	default:
		return tok, true
	}
}
