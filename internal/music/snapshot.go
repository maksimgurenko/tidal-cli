package music

import (
	"slices"
	"time"
)

type AccountID string
type PlaylistID string
type ItemID string

// ResourceKey retains the original resource type, including unknown types.
type ResourceKey struct {
	Type string
	ID   string
}

const (
	Tracks    = "tracks"
	Videos    = "videos"
	Artists   = "artists"
	Albums    = "albums"
	Playlists = "playlists"
)

// Occurrence preserves linkage even when details or the item ID are missing.
// Position counts all media from one in the original, unfiltered playlist.
type Occurrence struct {
	PlaylistID       PlaylistID
	Position         int
	Resource         ResourceKey
	ItemID           ItemID
	Track            *Track
	Other            *Media
	AccessLimitation string
}

// Media carries available details for non-track resources.
type Media struct {
	Title, Link string
	Duration    *time.Duration
}

type Snapshot struct {
	ID                       PlaylistID
	Name                     string
	Description              *string // A known empty description can be restored after an edit.
	Owner                    string
	OwnerID                  AccountID
	PlaylistType, Visibility string
	Link, Revision           string
	Entries                  []Occurrence
}

// Duration totals all known lengths, counting repeated occurrences separately.
// The second result flags a partial total.
func (s Snapshot) Duration() (total time.Duration, partial bool) {
	for _, e := range s.Entries {
		var d *time.Duration
		if e.Resource.Type == Tracks {
			if e.Track != nil {
				d = e.Track.Duration
			}
		} else if e.Other != nil {
			d = e.Other.Duration
		}
		if d == nil {
			partial = true
		} else {
			total += *d
		}
	}
	return total, partial
}

// Equal compares complete values. It does not establish read completeness
// or whether any occurrence is safely addressable for an edit.
func (s Snapshot) Equal(t Snapshot) bool {
	return s.ID == t.ID && s.Name == t.Name && sameValue(s.Description, t.Description) &&
		s.Owner == t.Owner && s.OwnerID == t.OwnerID && s.PlaylistType == t.PlaylistType &&
		s.Visibility == t.Visibility && s.Link == t.Link && s.Revision == t.Revision &&
		(s.Entries == nil) == (t.Entries == nil) && slices.EqualFunc(s.Entries, t.Entries, Occurrence.Equal)
}

func (e Occurrence) Equal(f Occurrence) bool {
	if e.PlaylistID != f.PlaylistID || e.Position != f.Position || e.Resource != f.Resource ||
		e.ItemID != f.ItemID || e.AccessLimitation != f.AccessLimitation ||
		(e.Track == nil) != (f.Track == nil) || (e.Other == nil) != (f.Other == nil) {
		return false
	}
	if e.Track != nil && !e.Track.Equal(*f.Track) {
		return false
	}
	return e.Other == nil || e.Other.Title == f.Other.Title && e.Other.Link == f.Other.Link &&
		sameValue(e.Other.Duration, f.Other.Duration)
}
