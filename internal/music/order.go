package music

import (
	"cmp"
	"errors"
	"math/big"
	"strings"
	"time"
)

// TrackComparator returns a comparison for a stable sort. Missing values
// follow all known values in either direction. Artist uses the first credit.
func TrackComparator(order string) (func(Track, Track) int, error) {
	key, direction, explicit := strings.Cut(order, ":")
	if explicit && direction != "asc" && direction != "desc" {
		return nil, errors.New("invalid track order direction")
	}
	desc := direction == "desc"
	switch key {
	case "bpm":
		return func(a, b Track) int { return compareDecimal(a.BPM.Value(), b.BPM.Value(), desc) }, nil
	case "popularity":
		return func(a, b Track) int { return compareDecimal(a.Popularity.Value(), b.Popularity.Value(), desc) }, nil
	case "duration":
		return func(a, b Track) int {
			return compareOptional(a.Duration, b.Duration, desc, func(x, y *time.Duration) int { return cmp.Compare(*x, *y) })
		}, nil
	case "title", "artist", "release-date":
		value := func(t Track) string {
			switch key {
			case "title":
				return t.Title
			case "artist":
				if len(t.Artists) == 0 {
					return ""
				}
				return t.Artists[0].Name
			default:
				return t.ReleaseDate
			}
		}
		return func(a, b Track) int {
			x, y := value(a), value(b)
			if x == "" || y == "" {
				return cmp.Compare(y, x)
			}
			if desc {
				return cmp.Compare(y, x)
			}
			return cmp.Compare(x, y)
		}, nil
	default:
		return nil, errors.New("invalid track order key")
	}
}

func compareDecimal(a, b *big.Rat, desc bool) int {
	return compareOptional(a, b, desc, (*big.Rat).Cmp)
}

func compareOptional[T any](a, b *T, desc bool, compare func(*T, *T) int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	case desc:
		return compare(b, a)
	default:
		return compare(a, b)
	}
}
