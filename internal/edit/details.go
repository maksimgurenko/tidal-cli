package edit

import (
	"fmt"

	"tidal-cli/internal/music"
)

// Details freezes only fields that actually change, including explicit empty descriptions.
func Details(s music.Snapshot, settings Settings) (PlanResult, error) {
	if settings == (Settings{}) {
		return PlanResult{}, fmt.Errorf("choose at least one playlist setting")
	}
	if settings.Name != nil {
		if n := len([]rune(*settings.Name)); n == 0 || n > 250 {
			return PlanResult{}, fmt.Errorf("playlist name requires 1 to 250 characters")
		}
		if *settings.Name == s.Name {
			settings.Name = nil
		}
	}
	if settings.Description != nil {
		if len([]rune(*settings.Description)) > 500 {
			return PlanResult{}, fmt.Errorf("playlist description exceeds 500 characters")
		}
		if s.Description != nil && *settings.Description == *s.Description {
			settings.Description = nil
		}
	}
	if settings.Visibility != nil && *settings.Visibility == s.Visibility {
		settings.Visibility = nil
	}
	d := Draft{Target: Playlist, Before: s, Final: OriginalSlots(s)}
	if settings != (Settings{}) {
		d.Operations = []Operation{{Op: OpEdit, Settings: settings}}
	}
	return Compile(d)
}

func Clear(s music.Snapshot) (PlanResult, error) {
	d := Draft{Target: Playlist, Before: s}
	for _, e := range s.Entries {
		d.Operations = append(d.Operations, Operation{Op: OpRemove, EntryID: e.ItemID, Ref: e.Resource})
	}
	return Compile(d)
}

func Delete(s music.Snapshot) (PlanResult, error) {
	return Compile(Draft{Target: Playlist, Before: s, Operations: []Operation{{Op: OpDelete}}})
}
