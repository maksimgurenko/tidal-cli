package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/selection"
)

func (in *Input) addSource(source string, excluded bool) {
	in.SelectionSources = append(in.SelectionSources, library.SelectionSource{Source: source, Excluded: excluded})
}

// SelectionRules converts validated options without rounding decimal bounds.
func (in Input) SelectionRules() (selection.Rules, error) {
	r := selection.Rules{
		KeepDuplicates: in.Value("duplicates") == "keep", Clean: in.Has("clean"), SpaceArtists: in.Has("space-artists"),
		Count: in.Int("count"), MaxPerArtist: in.Int("max-per-artist"),
		Key: in.Value("key"), Scale: in.Value("scale"), Order: in.Value("order"),
		MaxPopularity:   music.Popularity(in.Value("max-popularity")),
		ExcludedArtists: map[music.ArtistID]bool{},
	}
	for _, raw := range in.Options["exclude-artist"] {
		ref, _ := ParseRef(raw, "artist")
		r.ExcludedArtists[music.ArtistID(ref.ID)] = true
	}
	if in.Has("year") {
		lo, hi, _ := strings.Cut(in.Value("year"), "-")
		r.MinYear, _ = strconv.Atoi(lo)
		r.MaxYear, _ = strconv.Atoi(hi)
	}
	if !in.Has("section") {
		r.Sections = []selection.Section{selectionSection("", in.Value("duration"), in.Value("bpm"))}
	} else {
		var total time.Duration
		for _, raw := range in.Options["section"] {
			fields := strings.Split(raw, ":")
			s := selectionSection(fields[0], fields[1], fields[2])
			total += s.Target
			if total < 0 {
				return r, in.syntax("INVALID_VALUE", "Combined section duration is too long.")
			}
			r.Sections = append(r.Sections, s)
		}
	}
	return r, nil
}

func selectionSection(label, target, bpm string) selection.Section {
	lo, hi, _ := strings.Cut(bpm, "-")
	d, _ := time.ParseDuration(target)
	return selection.Section{Label: label, Target: d, MinBPM: music.BPM(lo), MaxBPM: music.BPM(hi)}
}

func (in Input) constraints() Row {
	c := Row{"duplicates": "skip", "clean": in.Has("clean"), "space-artists": in.Has("space-artists")}
	for _, key := range []string{"duplicates", "key", "scale", "year", "order", "bpm", "count", "max-per-artist", "max-popularity", "exclude-artist", "duration"} {
		if !in.Has(key) {
			continue
		}
		switch key {
		case "count", "max-per-artist":
			c[key] = in.Int(key)
		case "max-popularity":
			c[key] = number(in.Value(key))
		case "exclude-artist":
			c[key] = in.Options[key]
		case "duration":
			d, _ := time.ParseDuration(in.Value(key))
			c[key] = d.Seconds()
		default:
			c[key] = in.Value(key)
		}
	}
	return c
}

type SelectionReport struct {
	Sources     []library.SourceCoverage `json:"sources"`
	Constraints Row                      `json:"constraints"`
	Selected    []Row                    `json:"selected"`
	Sections    []Row                    `json:"sections"`
	Adjacent    []selection.AdjacentPair `json:"adjacent"`
}

func (in Input) SelectionResult(result library.SelectionResult, err error) (Result, error) {
	if errors.Is(err, selection.ErrLimit) {
		return Result{}, Fail(1, "SELECTION_LIMIT", "Use narrower sources or fewer constraints.")
	}
	report := SelectionReport{Sources: result.Sources, Constraints: in.constraints(), Selected: []Row{}, Sections: []Row{}, Adjacent: result.Adjacent}
	out := Result{Kind: "track", Columns: strings.Fields("id title artists duration bpm sources"), Report: &report}
	if err != nil {
		report.Adjacent = []selection.AdjacentPair{}
		for _, source := range report.Sources {
			if !source.Complete {
				out.Issues = append(out.Issues, Issue{Input: source.Source, Reason: "Source read incomplete."})
				return out, nil
			}
		}
		return Result{}, Fail(1, "SELECTION", "Could not build the selection.")
	}
	for i, s := range result.Sections {
		section := Row{
			"label": known(s.Label), "bpmMin": number(string(s.MinBPM)), "bpmMax": number(string(s.MaxBPM)),
			"target": nil, "gap": nil, "excess": nil,
			"achieved": s.Achieved.Seconds(), "partialDuration": s.PartialDuration,
			"selected": len(s.Selected), "excluded": s.Excluded,
		}
		if s.Target > 0 {
			section["target"] = s.Target.Seconds()
			section["gap"] = s.Gap.Seconds()
			section["excess"] = s.Excess.Seconds()
		}
		report.Sections = append(report.Sections, section)
		for _, c := range s.Selected {
			row := TrackRow(c.Track)
			sources := make([]string, len(c.Origins))
			origins := make([]Row, len(c.Origins))
			for j, o := range c.Origins {
				sources[j] = result.Sources[o.SourceIndex-1].Source
				origins[j] = Row{"sourceIndex": o.SourceIndex, "position": o.Position, "entryId": known(o.EntryID), "seed": known(o.Seed)}
			}
			row["sources"] = sources
			out.Data = append(out.Data, row)
			report.Selected = append(report.Selected, Row{"section": i + 1, "origins": origins})
		}
	}
	return out, nil
}

// Render only the producer's own report here. Piped reports on proposals
// remain separate, explicitly untrusted, and never interpreted as decisions.
func writeSelectionText(b *bytes.Buffer, raw json.RawMessage) error {
	var report struct {
		Sources               []library.SourceCoverage
		Constraints, Adjacent json.RawMessage
		Sections              []textRow
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return err
	}
	for _, src := range report.Sources {
		prefix := "From"
		if src.Excluded {
			prefix = "Exclude"
		}
		coverage := "complete"
		if !src.Complete {
			coverage = "incomplete"
		}
		fmt.Fprintf(b, "%s %s · %d examined · %s\n", prefix, Quote(src.Source), src.Examined, coverage)
	}
	fmt.Fprintf(b, "Constraints %s\n", cell("", report.Constraints))
	for _, s := range report.Sections {
		if string(s["label"]) != "null" {
			fmt.Fprintf(b, "%s · ", cell("", s["label"]))
		}
		if string(s["bpmMin"]) != "null" {
			fmt.Fprintf(b, "%s–%s BPM · ", cell("", s["bpmMin"]), cell("", s["bpmMax"]))
		}
		fmt.Fprintf(b, "%s selected · %s", cell("", s["selected"]), cell("duration", s["achieved"]))
		if string(s["partialDuration"]) == "true" {
			b.WriteString(" (partial)")
		}
		if string(s["target"]) != "null" {
			fmt.Fprintf(b, " of %s", cell("duration", s["target"]))
			if string(s["gap"]) != "0" {
				fmt.Fprintf(b, " · short by %s", cell("duration", s["gap"]))
			}
			if string(s["excess"]) != "0" {
				fmt.Fprintf(b, " · over by %s", cell("duration", s["excess"]))
			}
		}
		fmt.Fprintf(b, "\nExcluded %s\n", cell("", s["excluded"]))
	}
	if string(report.Adjacent) != "[]" {
		fmt.Fprintf(b, "Adjacent artists %s\n", cell("", report.Adjacent))
	}
	return nil
}
