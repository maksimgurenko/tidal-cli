package edit

import (
	"fmt"
	"slices"

	"tidal-cli/internal/music"
)

func initialSlots(d Draft) ([]Slot, error) {
	switch d.Target {
	case Playlist:
		if d.Before.ID == "" {
			return nil, fmt.Errorf("missing playlist ID")
		}
		if _, err := indexEntries(d.Before); err != nil {
			return nil, err
		}
	case NewPlaylist, Collection:
		if !d.Before.Equal(music.Snapshot{}) {
			return nil, fmt.Errorf("unexpected playlist before %s", d.Target)
		}
		if d.Target == NewPlaylist && (len(d.Operations) == 0 || d.Operations[0].Op != OpCreate) {
			return nil, fmt.Errorf("missing creation")
		}
	default:
		return nil, fmt.Errorf("invalid target")
	}
	members := map[music.ResourceKey]bool{}
	for i, o := range d.Operations {
		if (o.Op == OpSave || o.Op == OpUnsave) != (d.Target == Collection) {
			return nil, fmt.Errorf("wrong target for %s", o.Op)
		}
		if d.Target == Collection {
			if members[o.Ref] {
				return nil, fmt.Errorf("repeated membership change")
			}
			members[o.Ref] = true
		}
		if o.Op == OpCreate && (i != 0 || d.Target != NewPlaylist) || o.Op == OpDelete && (d.Target != Playlist || i != len(d.Operations)-1) {
			return nil, fmt.Errorf("invalid %s sequence", o.Op)
		}
	}
	return OriginalSlots(d.Before), nil
}

func indexEntries(s music.Snapshot) (map[music.ItemID]int, error) {
	seen := make(map[music.ItemID]int, len(s.Entries))
	for i, e := range s.Entries {
		if e.PlaylistID != s.ID || e.Position != i+1 {
			return nil, fmt.Errorf("wrong playlist or position at entry %d", i+1)
		}
		if e.ItemID == "" || e.Resource.Type == "" || e.Resource.ID == "" {
			return nil, fmt.Errorf("missing identity at position %d", e.Position)
		}
		if seen[e.ItemID] != 0 {
			return nil, fmt.Errorf("ambiguous entry ID %q", e.ItemID)
		}
		seen[e.ItemID] = e.Position
	}
	return seen, nil
}

// Valid checks static request constraints during planning and before
// dispatch of a stored plan, including plans from earlier versions.
func (o Operation) Valid() bool {
	if len([]rune(o.EntryID)) > 36 || len([]rune(o.BeforeEntryID)) > 36 {
		return false
	}
	allowed := Operation{Op: o.Op}
	switch o.Op {
	case OpCreate, OpEdit:
		if o.Settings == (Settings{}) {
			return false
		}
		allowed.Settings = o.Settings
	case OpDelete:
	case OpSave, OpUnsave:
		switch o.Ref.Type {
		case music.Tracks, music.Artists, music.Albums, music.Playlists:
			allowed.Label = o.Label
			allowed.Ref = o.Ref
		default:
			return false
		}
	case OpAdd:
		if o.Ref.Type != music.Tracks || o.Track != nil && o.Track.ResourceKey() != o.Ref {
			return false
		}
		allowed.Ref, allowed.Track = o.Ref, o.Track
		allowed.KeepDuplicates, allowed.Separate = o.KeepDuplicates, o.Separate
		allowed.BeforeEntryID = o.BeforeEntryID
	case OpMove, OpRemove:
		if o.EntryID == "" || o.EntryID == o.BeforeEntryID || o.Ref.Type != music.Tracks && o.Ref.Type != music.Videos {
			return false
		}
		allowed.EntryID, allowed.Ref = o.EntryID, o.Ref
		if o.Op == OpMove {
			allowed.BeforeEntryID = o.BeforeEntryID
		} else {
			allowed.Separate = o.Separate
		}
	default:
		return false
	}
	return o == allowed && (o.Ref.Type == "" || o.Ref.ID != "")
}

func apply(s *music.Snapshot, slots []Slot, o Operation, n int) ([]Slot, error) {
	if !o.Valid() {
		return nil, fmt.Errorf("invalid operation or fields for %q", o.Op)
	}
	switch o.Op {
	case OpCreate, OpEdit:
		m := o.Settings
		if o.Op == OpCreate && (m.Name == nil || m.Description == nil || m.Visibility == nil) {
			return nil, fmt.Errorf("incomplete creation settings")
		}
		if m.Name != nil {
			if *m.Name == "" {
				return nil, fmt.Errorf("empty name")
			}
			s.Name = *m.Name
		}
		if m.Description != nil {
			s.Description = m.Description
		}
		if m.Visibility != nil {
			if *m.Visibility != "PUBLIC" && *m.Visibility != "UNLISTED" {
				return nil, fmt.Errorf("invalid visibility")
			}
			s.Visibility = *m.Visibility
		}
		return slots, nil
	case OpDelete:
		*s = music.Snapshot{}
		return nil, nil
	case OpSave, OpUnsave:
		return slots, nil
	}
	slot := Slot{Addition: n}
	e := music.Occurrence{PlaylistID: s.ID, Resource: o.Ref, Track: o.Track}
	if o.Op == OpMove || o.Op == OpRemove {
		slot = Slot{EntryID: o.EntryID}
		i := slices.Index(slots, slot)
		if i < 0 || s.Entries[i].Resource != o.Ref {
			return nil, fmt.Errorf("missing or mismatched entry %q", o.EntryID)
		}
		e = s.Entries[i]
		slots = slices.Delete(slots, i, i+1)
		s.Entries = slices.Delete(s.Entries, i, i+1)
		if o.Op == OpRemove {
			return slots, nil
		}
	}
	pos := len(slots)
	if o.BeforeEntryID != "" {
		pos = slices.Index(slots, Slot{EntryID: o.BeforeEntryID})
		if pos < 0 {
			return nil, fmt.Errorf("missing anchor %q", o.BeforeEntryID)
		}
	}
	s.Entries = slices.Insert(s.Entries, pos, e)
	return slices.Insert(slots, pos, slot), nil
}
