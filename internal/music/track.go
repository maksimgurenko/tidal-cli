package music

import (
	"math/big"
	"time"
)

type TrackID string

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
	for _, c := range b {
		if c != '.' && (c < '0' || c > '9') {
			return nil
		}
	}
	v, _ := new(big.Rat).SetString(string(b))
	return v
}

type Track struct {
	ID           TrackID
	BPM          BPM
	Duration     *time.Duration
	Availability Availability
}
