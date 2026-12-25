package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"
)

// Quote renders one supplied string, including for use in a Fail message.
// JSON handles ASCII controls and delimiters. Escape invisible Unicode too.
func Quote(s string) string {
	b, _ := json.Marshal(s)
	return visible(string(b))
}

func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsPrint(r) {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type textRow map[string]json.RawMessage

func cell(field string, raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "unknown"
	}
	if field == "duration" {
		if seconds, err := strconv.ParseFloat(string(raw), 64); err == nil {
			return fmt.Sprintf("%d:%02d", int(seconds)/60, int(seconds)%60)
		}
	}
	if field == "artists" && raw[0] == '[' {
		var names []json.RawMessage
		if json.Unmarshal(raw, &names) == nil {
			parts := make([]string, len(names))
			for n, v := range names {
				parts[n] = cell("", v)
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
	}
	return visible(string(raw))
}

// Use the same encoded values as JSON, including nested fields and reports.
// No free text reaches the terminal via a Stringer or raw formatter.
func (r Result) text(encoded []byte, path string) ([]byte, error) {
	var values struct {
		Data   []textRow       `json:"data"`
		Report json.RawMessage `json:"report"`
	}
	if err := json.Unmarshal(encoded, &values); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if r.preview != nil {
		renderPreview(&b, *r.preview, values.Data[0])
	} else if r.Kind == "proposal" {
		for _, row := range values.Data {
			for _, key := range slices.Sorted(maps.Keys(row)) {
				if key != "changes" {
					fmt.Fprintf(&b, "%s: %s\n", Quote(key), cell(key, row[key]))
				}
			}
			if raw, ok := row["changes"]; ok {
				var changes []json.RawMessage
				if err := json.Unmarshal(raw, &changes); err != nil {
					return nil, err
				}
				for n, change := range changes {
					fmt.Fprintf(&b, "Change %d · %s\n", n+1, cell("", change))
				}
			}
		}
	} else if len(values.Data) > 0 {
		columns := r.Columns
		if path == "analyze tempo" && values.Data[0]["positions"] != nil {
			row := values.Data[0]
			fmt.Fprintf(&b, "Playlist %s\n", cell("playlistId", row["playlistId"]))
			values.Data = nil
			if err := json.Unmarshal(row["positions"], &values.Data); err != nil {
				return nil, err
			}
			columns = []string{"position", "bpm"}
		}
		if len(columns) == 0 && path == "playlist list" {
			columns = strings.Fields("id name owner ownerId visibility trackCount entryCount duration")
		}
		if len(columns) == 0 && path == "search track" {
			columns = strings.Fields("id title artists album version duration")
		}
		if len(columns) == 0 {
			keys := map[string]bool{}
			for _, row := range values.Data {
				for key := range row {
					keys[key] = true
				}
			}
			columns = slices.Sorted(maps.Keys(keys))
		}
		table := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		header := make([]string, len(columns))
		for n, key := range columns {
			header[n] = visible(strings.ToUpper(key))
		}
		fmt.Fprintln(table, strings.Join(header, "\t"))
		for _, row := range values.Data {
			fields := make([]string, len(columns))
			for n, key := range columns {
				fields[n] = cell(key, row[key])
			}
			fmt.Fprintln(table, strings.Join(fields, "\t"))
		}
		if err := table.Flush(); err != nil {
			return nil, err
		}
	}
	if values.Report != nil && path == "select" {
		if err := writeSelectionText(&b, values.Report); err != nil {
			return nil, err
		}
	} else if values.Report != nil {
		fmt.Fprintf(&b, "Untrusted report: %s\n", cell("", values.Report))
	}
	if r.Page != nil && r.Page.Next != nil {
		fmt.Fprintf(&b, "Next cursor: %s\n", Quote(*r.Page.Next))
	}
	for _, issue := range r.Issues {
		fmt.Fprintf(&b, "Incomplete: %s · %s\n", Quote(issue.Input), Quote(issue.Reason))
	}
	return b.Bytes(), nil
}
