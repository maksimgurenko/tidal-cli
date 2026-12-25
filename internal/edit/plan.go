package edit

import (
	"fmt"
	"slices"

	"tidal-cli/internal/music"
)

// Provisional until T52 validates T49. These ceilings confer no live access.
const (
	MaxEntries  = 100
	MaxRequests = 25
	MaxBatch    = 50
)

type Target string

const (
	Playlist    Target = "playlist" // Before.ID identifies the playlist.
	NewPlaylist Target = "new"      // Bound only after verified creation.
	Collection  Target = "collection"
)

type Op string

const (
	OpCreate Op = "create"
	OpEdit   Op = "edit"
	OpDelete Op = "delete"
	OpAdd    Op = "add"
	OpRemove Op = "remove"
	OpMove   Op = "move"
	OpSave   Op = "save"
	OpUnsave Op = "unsave"
)

// Slot identifies one original occurrence or one insertion, never both.
type Slot struct {
	EntryID  music.ItemID
	Addition int
}

type Settings struct {
	Name, Description, Visibility *string
}

// Operation is one resolved change. For collection operations the precondition
// is absent for save and present for unsave. The expected result is the inverse.
type Operation struct {
	Label                  string `json:",omitempty"` // frozen collection preview label
	Op                     Op
	Ref                    music.ResourceKey
	EntryID, BeforeEntryID music.ItemID
	Settings               Settings
	Track                  *music.Track // addition details, when supplied
	KeepDuplicates         bool
	Separate               bool // isolate each half of a replacement from adjacent batches
}

type Skip struct {
	Input  int
	Entry  music.Occurrence
	Reason string
}

// Draft.Final is the independently intended slot order, empty for deletion
// or collection changes. Insertion numbers count all operations from one.
type Draft struct {
	Target     Target
	Before     music.Snapshot
	Operations []Operation
	Final      []Slot
	Skips      []Skip
}

type Change struct {
	Operation
	Number, Request int
}

// First and Last are inclusive change numbers in payload order. The initial
// state is PlanResult.Before, then each After is the next request's input.
// After is zero for deletion or collection. Slots align with After.Entries.
type Request struct {
	First, Last int
	After       music.Snapshot
	Slots       []Slot
}

type PlanResult struct {
	Target        Target
	Before, After music.Snapshot
	Selected      []music.Occurrence
	Skips         []Skip
	Changes       []Change
	Requests      []Request
}

// LimitError is an impossible edit (exit 4). No partial plan may be approved.
type LimitError struct{ Entries, Requests int }

func (e *LimitError) Error() string {
	return fmt.Sprintf("edit requires %d entries (limit %d) and %d mutation requests (limit %d); try a smaller edit", e.Entries, MaxEntries, e.Requests, MaxRequests)
}

func compatible(a, b Operation) bool {
	if a.Separate || b.Separate || a.Op != b.Op {
		return false
	}
	return a.Op == OpRemove || a.Op == OpAdd && a.BeforeEntryID == b.BeforeEntryID && a.KeepDuplicates == b.KeepDuplicates
}

// Count the entire edit before allocating any intermediate snapshots.
func batches(d Draft) ([]Request, error) {
	size := len(d.Before.Entries)
	peak, count := size, 0
	var requests []Request
	for i := 0; i < len(d.Operations); {
		first := d.Operations[i]
		end := i + 1
		for end < len(d.Operations) && end-i < MaxBatch && compatible(first, d.Operations[end]) {
			end++
		}
		switch first.Op {
		case OpRemove:
			size -= end - i
		case OpAdd:
			size += end - i
		}
		peak = max(peak, size)
		count++
		if count <= MaxRequests {
			requests = append(requests, Request{First: i + 1, Last: end})
		}
		i = end
	}
	if peak > MaxEntries || count > MaxRequests {
		return nil, &LimitError{peak, count}
	}
	return requests, nil
}

// Compile freezes payload order and simulates each request without I/O.
// As in music.Snapshot, callers must treat linked metadata as read-only.
func Compile(d Draft) (PlanResult, error) {
	requests, err := batches(d)
	if err != nil {
		return PlanResult{}, err
	}
	slots, err := initialSlots(d)
	if err != nil {
		return PlanResult{}, err
	}
	p := PlanResult{Target: d.Target, Before: d.Before, Skips: slices.Clone(d.Skips), Requests: requests}
	p.Before.Entries = slices.Clone(d.Before.Entries)
	state := p.Before
	for i := range requests {
		r := &requests[i]
		state.Entries = slices.Clone(state.Entries)
		slots = slices.Clone(slots)
		for n := r.First; n <= r.Last; n++ {
			op := d.Operations[n-1]
			slots, err = apply(&state, slots, op, n)
			if err != nil {
				return PlanResult{}, fmt.Errorf("change %d: %w", n, err)
			}
			p.Changes = append(p.Changes, Change{Operation: op, Number: n, Request: i + 1})
		}
		for j := range state.Entries {
			state.Entries[j].Position = j + 1
		}
		r.After, r.Slots = state, slots
	}
	if !slices.Equal(slots, d.Final) {
		return PlanResult{}, fmt.Errorf("simulated order differs from intended order")
	}
	p.After = state
	p.After.Entries = slices.Clone(state.Entries)
	return p, nil
}

// Validate checks a supplied plan before preview, including its boundaries,
// intermediate snapshots and current ceilings. Never replace an approved plan
// with a recompiled one.
func (p PlanResult) Validate() error {
	d := Draft{Target: p.Target, Before: p.Before}
	for _, c := range p.Changes {
		d.Operations = append(d.Operations, c.Operation)
	}
	if len(p.Requests) > 0 {
		d.Final = p.Requests[len(p.Requests)-1].Slots
	} else {
		d.Final = OriginalSlots(p.Before)
	}
	want, err := Compile(d)
	if err != nil {
		return err
	}
	if len(p.Requests) != len(want.Requests) || !p.After.Equal(want.After) {
		return fmt.Errorf("inconsistent plan result")
	}
	for i, c := range p.Changes {
		if c.Number != i+1 || c.Request != want.Changes[i].Request {
			return fmt.Errorf("invalid change mapping at %d", i+1)
		}
	}
	for i, r := range p.Requests {
		w := want.Requests[i]
		if r.First != w.First || r.Last != w.Last || !r.After.Equal(w.After) || !slices.Equal(r.Slots, w.Slots) {
			return fmt.Errorf("inconsistent request %d", i+1)
		}
	}
	return nil
}

func OriginalSlots(s music.Snapshot) []Slot {
	slots := make([]Slot, len(s.Entries))
	for i, e := range s.Entries {
		slots[i].EntryID = e.ItemID
	}
	return slots
}
