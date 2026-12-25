package music

import (
	"math/big"
	"slices"
	"time"
)

type TrackID string
type ArtistID string
type AlbumID string

type ArtistCredit struct {
	ID   ArtistID
	Name string
}

type Availability uint8

const (
	UnknownAvailability Availability = iota
	Available
	Unavailable
)

// BPM preserves the supplied decimal digits. Empty means unknown.
type BPM string

// Value returns the exact nonnegative decimal, or nil if missing or invalid.
func (b BPM) Value() *big.Rat {
	return decimal(string(b))
}

// Popularity keeps the supplied 0–1 score, including a known zero.
type Popularity string

func (p Popularity) Value() *big.Rat {
	v := decimal(string(p))
	if v == nil || v.Num().Cmp(v.Denom()) > 0 {
		return nil
	}
	return v
}

func decimal(s string) *big.Rat {
	for _, c := range s {
		if c != '.' && (c < '0' || c > '9') {
			return nil
		}
	}
	v, _ := new(big.Rat).SetString(s)
	return v
}

// Empty text and nil values mean unknown. A supplied empty list stays
// non-nil. Availability applies only to the indicated region.
type Track struct {
	ID             TrackID
	Title, Version string
	Artists        []ArtistCredit
	Album          string
	AlbumID        AlbumID
	ReleaseDate    string
	Duration       *time.Duration
	BPM            BPM
	Key, Scale     string
	Explicit       *bool
	Popularity     Popularity
	ISRC           string
	Quality, Moods []string
	Region         string
	Availability   Availability
	Alternatives   []TrackID
	Link           string
}

func (t Track) ResourceKey() ResourceKey {
	return ResourceKey{Type: Tracks, ID: string(t.ID)}
}

// Equal compares the supplied details, including decimal precision and presence.
func (t Track) Equal(u Track) bool {
	return t.ID == u.ID && t.Title == u.Title && t.Version == u.Version &&
		sameList(t.Artists, u.Artists) && t.Album == u.Album && t.AlbumID == u.AlbumID &&
		t.ReleaseDate == u.ReleaseDate && sameValue(t.Duration, u.Duration) &&
		t.BPM == u.BPM && t.Key == u.Key && t.Scale == u.Scale &&
		sameValue(t.Explicit, u.Explicit) && t.Popularity == u.Popularity &&
		t.ISRC == u.ISRC && sameList(t.Quality, u.Quality) && sameList(t.Moods, u.Moods) &&
		t.Region == u.Region && t.Availability == u.Availability &&
		sameList(t.Alternatives, u.Alternatives) && t.Link == u.Link
}

func sameValue[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sameList[T comparable](a, b []T) bool {
	return (a == nil) == (b == nil) && slices.Equal(a, b)
}
