package cli

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func renderPreview(b *bytes.Buffer, p review.Proposal, row textRow) {
	fmt.Fprintf(b, "Account %s · %s · Target %s\n", Quote(string(p.AccountID)), Quote(p.Country), cell("", row["target"]))
	if p.ID == "" {
		fmt.Fprintln(b, "Unchanged · no effective changes")
	} else {
		fmt.Fprintf(b, "Proposal %s · %s until %s\n", Quote(p.ID), Quote(p.State), p.Deadline.UTC().Format(time.RFC3339Nano))
	}
	plan := p.Plan
	if plan.Target == edit.Playlist {
		renderSnapshot(b, "Before", plan.Before, nil)
	}
	if len(plan.Requests) > 1 && plan.Changes[0].Op == edit.OpMove {
		fmt.Fprintln(b, "Warning · stopping between moves may leave a partial order.")
	}
	for i, r := range plan.Requests {
		fmt.Fprintf(b, "Request %d\n", i+1)
		for _, c := range plan.Changes[r.First-1 : r.Last] {
			fmt.Fprintf(b, "Change %d · %s", c.Number, Quote(string(c.Op)))
			if c.Ref.ID != "" {
				fmt.Fprintf(b, " %s", Quote(mediaType(c.Ref.Type)+":"+c.Ref.ID))
			}
			if c.Label != "" {
				fmt.Fprintf(b, " · %s", Quote(c.Label))
			}
			if c.EntryID != "" {
				fmt.Fprintf(b, " entry %s", Quote(string(c.EntryID)))
			}
			switch c.Op {
			case edit.OpCreate, edit.OpEdit:
				for _, v := range []struct {
					label string
					value *string
				}{{"name", c.Settings.Name}, {"description", c.Settings.Description}, {"visibility", c.Settings.Visibility}} {
					if v.value != nil {
						fmt.Fprintf(b, " · %s %s", v.label, Quote(*v.value))
					}
				}
			case edit.OpDelete:
				fmt.Fprint(b, " · playlist and all entries above will be lost")
			case edit.OpSave:
				fmt.Fprint(b, " · absent → present")
			case edit.OpUnsave:
				fmt.Fprint(b, " · present → absent")
			case edit.OpMove, edit.OpAdd:
				if c.BeforeEntryID == "" {
					fmt.Fprint(b, " at end")
				} else {
					fmt.Fprintf(b, " before entry %s", Quote(string(c.BeforeEntryID)))
				}
			}
			fmt.Fprintln(b)
		}
	}
	for _, s := range plan.Skips {
		fmt.Fprintf(b, "Skipped input %d", s.Input)
		if plan.Target == edit.Collection && s.Input > 0 && s.Input <= len(p.Inputs) {
			key := p.Inputs[s.Input-1]
			fmt.Fprintf(b, " · %s", Quote(mediaType(key.Type)+":"+key.ID))
		}
		fmt.Fprintf(b, " · %s\n", Quote(s.Reason))
	}
	if plan.After.ID != "" || plan.Target == edit.NewPlaylist {
		var slots []edit.Slot
		if len(plan.Requests) > 0 {
			slots = plan.Requests[len(plan.Requests)-1].Slots
		}
		renderSnapshot(b, "After", plan.After, slots)
	}
	for _, key := range slices.Sorted(maps.Keys(row)) {
		switch key {
		case "accountId", "target", "before", "after", "changes", "skipped", "id", "state", "deadline":
			continue
		}
		fmt.Fprintf(b, "%s · %s\n", Quote(key), cell(key, row[key]))
	}
}

func renderSnapshot(b *bytes.Buffer, label string, s music.Snapshot, slots []edit.Slot) {
	description := "unknown"
	if s.Description != nil {
		description = Quote(*s.Description)
	}
	fmt.Fprintf(b, "%s · %s · description %s · %s", label, Quote(s.Name), description, Quote(s.Visibility))
	if s.Visibility == "UNLISTED" {
		fmt.Fprint(b, " (accessible by link)")
	}
	fmt.Fprintln(b)
	tracks := 0
	for i, e := range s.Entries {
		entry := Quote(string(e.ItemID))
		if e.ItemID == "" {
			entry = fmt.Sprintf("addition %d", slots[i].Addition)
		}
		fmt.Fprintf(b, "  %d · %s · %s", e.Position, entry, Quote(mediaType(e.Resource.Type)+":"+e.Resource.ID))
		var d *time.Duration
		if e.Resource.Type == music.Tracks {
			tracks++
			if e.Track != nil {
				d = e.Track.Duration
				if e.Track.Title != "" {
					fmt.Fprintf(b, " · %s", Quote(e.Track.Title))
				}
				if e.Track.Version != "" {
					fmt.Fprintf(b, " (%s)", Quote(e.Track.Version))
				}
			}
		} else if e.Other != nil {
			d = e.Other.Duration
			if e.Other.Title != "" {
				fmt.Fprintf(b, " · %s", Quote(e.Other.Title))
			}
		}
		if e.AccessLimitation != "" {
			fmt.Fprintf(b, " · %s", Quote(e.AccessLimitation))
		}
		if d == nil {
			fmt.Fprintln(b, " · unknown")
		} else {
			fmt.Fprintf(b, " · %d:%02d\n", *d/time.Minute, *d/time.Second%60)
		}
	}
	total, partial := s.Duration()
	fmt.Fprintf(b, "  %d entries · %d tracks · %d:%02d", len(s.Entries), tracks, total/time.Minute, total/time.Second%60)
	if partial {
		fmt.Fprint(b, " (partial duration)")
	}
	fmt.Fprintln(b)
}
