package main

import (
	"bytes"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"tidal-cli/internal/cli"
)

func TestI01DuplicatesSmoke(t *testing.T) {
	f := newCatalogFixture(t, entryFixture(t, false))
	f.setup(t)
	entries := f.page(t, "entry", strings.Fields("playlist entries p7 --track 101 --all --fields id,entryId,position")...)
	var want []any
	for _, row := range entries.Data {
		want = append(want, map[string]any(row))
	}
	out, _ := f.run(t, 0, "analyze", "duplicates", "p7", "--json")
	report := showResult(t, out, "duplicates", 1)
	if len(want) != 2 || report.Status != "ok" || !reflect.DeepEqual(report.Data[0], cli.Row{"playlistId": "p7", "by": "id", "groups": []any{map[string]any{"value": "101", "entries": want, "extra": float64(1)}}}) {
		t.Fatal(out)
	}
	out, _ = f.run(t, 0, "analyze", "duplicates", "p7")
	if !strings.Contains(out, "e71") || !strings.Contains(out, "e73") {
		t.Fatal(out)
	}
}

func TestI04IncompleteAvailability(t *testing.T) {
	f := newCatalogFixture(t, entryFixture(t, true))
	f.setup(t)
	out, _ := f.run(t, 6, "analyze", "availability", "p7", "--json")
	got := showResult(t, out, "availability", 1)
	if got.Status != "incomplete" || len(got.Issues) != 1 || got.Issues[0].Input != "playlist:p7" || !reflect.DeepEqual(got.Data[0], cli.Row{"playlistId": "p7", "entries": []any{
		map[string]any{"id": "101", "position": float64(2), "entryId": "e71", "availability": nil},
		map[string]any{"id": "104", "position": float64(4), "entryId": "e72", "availability": "unavailable"},
	}}) {
		t.Fatal(out)
	}
	out, _ = f.run(t, 6, "analyze", "alternatives", "p7", "--position", "4", "--json")
	row := showResult(t, out, "alternatives", 1).Data[0]
	if row["entryId"] != "e72" || row["reason"] == nil || row["candidates"] != nil {
		t.Fatal(out)
	}

}

func TestI02I04I05Maintenance(t *testing.T) {
	const items = `{"data":[{"type":"videos","id":"v"},{"type":"tracks","id":"alt","meta":{"itemId":"e2"}},{"type":"tracks","id":"old","meta":{"itemId":"e3"}},{"type":"tracks","id":"missing"}],
 "included":[{"type":"tracks","id":"old","attributes":{"isrc":"USABC2400001","title":"Original"},"relationships":{"usageRules":{"data":{"type":"usageRules","id":"no"}}}},
 {"type":"tracks","id":"alt","attributes":{"isrc":"USABC2400001"},"relationships":{"usageRules":{"data":{"type":"usageRules","id":"yes"}}}},
 {"type":"tracks","id":"missing","relationships":{"usageRules":{"data":{"type":"usageRules","id":"no"}}}},
 {"type":"usageRules","id":"yes","attributes":{"countryCode":"MX","subscription":["STREAM"]}},
 {"type":"usageRules","id":"no","attributes":{"countryCode":"MX","subscription":[]}}]}`
	for _, mode := range []string{"candidate", "none", "failed"} {
		t.Run(mode, func(t *testing.T) {
			f := newCatalogFixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v2/playlists/p7":
					fmt.Fprint(w, playlistMeta)
				case "/v2/playlists/p7/relationships/items":
					fmt.Fprint(w, items)
				case "/v2/tracks":
					if r.URL.Query().Get("filter[isrc]") != "USABC2400001" {
						t.Error(r.URL)
					}
					switch mode {
					case "candidate":
						fmt.Fprint(w, `{"data":[{"type":"tracks","id":"alt","attributes":{"isrc":"USABC2400001","title":"Alternate"},"relationships":{"usageRules":{"data":{"type":"usageRules","id":"yes"}}}}],"included":[{"type":"usageRules","id":"yes","attributes":{"countryCode":"MX","subscription":["STREAM"]}}]}`)
					case "none":
						fmt.Fprint(w, `{"data":[]}`)
					case "failed":
						w.Header().Set("Retry-After", "32")
						w.WriteHeader(429)
					}
				default:
					t.Error(r.URL)
				}
			})
			f.setup(t)
			exit := 0
			if mode == "failed" {
				exit = 6
			}
			args := strings.Fields("analyze alternatives p7 --position 3")
			out, diag := f.run(t, exit, append(args, "--json")...)
			got := showResult(t, out, "alternatives", 1)
			row := got.Data[0]
			original := row["original"].(map[string]any)
			if row["playlistId"] != "p7" || row["position"] != float64(3) || row["entryId"] != "e3" || original["id"] != "old" || original["availability"] != "unavailable" {
				t.Fatal(out)
			}
			switch mode {
			case "none":
				if !reflect.DeepEqual(row["candidates"], []any{}) || row["reason"] != nil {
					t.Fatal(out)
				}
				return
			case "failed":
				if row["candidates"] != nil || row["reason"] == nil || got.Status != "incomplete" || len(got.Issues) != 1 || !strings.Contains(diag, "32 seconds") {
					t.Fatal(out, diag)
				}
				return
			}
			candidates := row["candidates"].([]any)
			if len(candidates) != 1 || candidates[0].(map[string]any)["id"] != "alt" || row["reason"] != nil {
				t.Fatal(out)
			}
			out, _ = f.run(t, 0, args...)
			if !strings.Contains(out, "Original") || !strings.Contains(out, "Alternate") {
				t.Fatal(out)
			}
			for _, command := range []string{"analyze duplicates p7 --by isrc", "analyze availability p7"} {
				args := strings.Fields(command)
				out, _ = f.run(t, 0, args...)
				if !strings.Contains(out, "e3") {
					t.Fatal(out)
				}
				out, _ = f.run(t, 0, append(args, "--json")...)
				row := showResult(t, out, args[1], 1).Data[0]
				if args[1] == "duplicates" {
					g := row["groups"].([]any)[0].(map[string]any)
					if g["value"] != "USABC2400001" || len(g["entries"].([]any)) != 2 || !strings.Contains(out, `"extra":null`) {
						t.Fatal(out)
					}
				} else if row["entries"].([]any)[0].(map[string]any)["availability"] != "available" {
					t.Fatal(out)
				}
			}
			cmd := fixtureCommand(t, f.profile, f.server, f.now, "analyze", "alternatives", "p7", "--position", "4", "--json")
			var notes bytes.Buffer
			cmd.Stderr = &notes
			b, err := cmd.Output()
			if err != nil || !strings.Contains(notes.String(), "No ISRC") || !strings.Contains(string(b), `"candidates":null`) {
				t.Fatal(err, notes.String(), string(b))
			}
			for _, pos := range []string{"1", "5"} {
				f.run(t, 4, "analyze", "alternatives", "p7", "--position", pos)
			}
		})
	}
}
