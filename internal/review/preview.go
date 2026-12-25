package review

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

type Scope struct {
	ClientID  string
	AccountID music.AccountID
}

// Payload is the versioned document covered by ID. Never reconstruct it
// from a journal or encode it again to check a stored digest.
type Payload struct {
	Version int
	Nonce   string
	Expires time.Time
	Scope
	Country    string
	Grants     []string
	Command    string
	Inputs     []music.ResourceKey
	Positions  []int
	Duplicates string
	Report     json.RawMessage
	Plan       edit.PlanResult
}

type Proposal struct {
	ID string
	Payload
	State    string
	Deadline time.Time
	Revision int
	Progress *Progress
}

var (
	ErrUnusable = errors.New("unusable proposal")
	ErrAccess   = errors.New("missing required access")
	ErrReadOnly = errors.New("playlist is read-only")
	ErrRenamed  = errors.New("playlist name changed during resolution")
	ErrEvidence = errors.New("missing required evidence")
)

type Impossible struct{ Reason string }

func (e *Impossible) Error() string { return e.Reason }

type InspectionRequired struct{ ID string }

func (e *InspectionRequired) Error() string { return "inspect proposal " + e.ID }

func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func Decode(scope Scope, id string, data []byte) (Payload, error) {
	var p Payload
	if Digest(data) != id || json.Unmarshal(data, &p) != nil || p.Version != 1 || p.Scope != scope || p.Nonce == "" || p.Expires.IsZero() || len(p.Plan.Changes) == 0 {
		return Payload{}, ErrUnusable
	}
	return p, nil
}

type PreviewStore interface {
	CheckReports(context.Context, Scope) error
	InsertProposal(context.Context, Scope, string, []byte) error
	Load(context.Context, Scope, string) (Proposal, error)
}

type Evidence interface {
	Playlist(context.Context, music.PlaylistID) (music.Snapshot, error)
	Favorites(context.Context, string) ([]music.ResourceKey, error)
}

type Policy struct {
	Require                 func(...string) error
	MaxEntries, MaxRequests int
}

var commands = map[edit.Op]string{
	edit.OpCreate: "playlist create", edit.OpEdit: "playlist edit", edit.OpDelete: "playlist delete",
	edit.OpAdd: "playlist add", edit.OpRemove: "playlist remove", edit.OpMove: "playlist move",
	edit.OpSave: "collection save", edit.OpUnsave: "collection remove",
}

// Readback needs only the service used to verify the attempted operation.
// A build may have withdrawn permission to send while retaining that reader.
func (g Policy) readback(op edit.Op) error {
	if g.Require == nil {
		return ErrUnusable
	}
	switch op {
	case edit.OpSave, edit.OpUnsave:
		return g.Require("collection list", "collection check")
	case edit.OpDelete:
		return g.Require("playlist list")
	case edit.OpCreate, edit.OpAdd, edit.OpEdit, edit.OpRemove, edit.OpMove:
		return g.Require("playlist entries")
	}
	return ErrUnusable
}

// Check applies the current build's gates to the original request boundaries.
func (g Policy) Check(command string, p edit.PlanResult) error {
	if g.Require == nil || g.MaxEntries <= 0 || g.MaxRequests <= 0 || command == "" {
		return errors.New("edits disabled")
	}
	if err := g.Require(command); err != nil {
		return err
	}
	if p.Target == edit.Playlist {
		if err := g.Require("playlist entries"); err != nil {
			return err
		}
	}
	for _, c := range p.Changes {
		if err := g.readback(c.Op); err != nil {
			return err
		}
		if c.Op == edit.OpAdd {
			if err := g.Require("show"); err != nil {
				return err
			}
		}
		if commands[c.Op] == "" {
			return ErrUnusable
		}
		if err := g.Require(commands[c.Op]); err != nil {
			return err
		}
	}
	peak := len(p.Before.Entries)
	for _, r := range p.Requests {
		peak = max(peak, len(r.After.Entries))
	}
	if peak > g.MaxEntries || len(p.Requests) > g.MaxRequests {
		return &Impossible{fmt.Sprintf("edit requires %d entries (limit %d) and %d mutation requests (limit %d). Try a smaller edit.", peak, g.MaxEntries, len(p.Requests), g.MaxRequests)}
	}
	return nil
}

type Environment struct {
	Scope
	Country  string
	Grants   []string
	Evidence LiveEvidence
	Store    PreviewStore
	Policy   Policy
	Now      func() time.Time
}

type Intent struct {
	Command      string
	Target       edit.Target
	PlaylistID   music.PlaylistID
	PlaylistName string
	Inputs       []music.ResourceKey
	Positions    []int
	Duplicates   string
	Report       json.RawMessage
	Plan         func(music.Snapshot) (edit.PlanResult, error)
}

func RequiredGrants(target edit.Target) []string {
	if target == edit.Collection {
		return []string{"user.read", "collection.read", "collection.write"}
	}
	return []string{"user.read", "playlists.read", "playlists.write"}
}

// Preview runs under the caller's profile lock. Only matched complete
// observations may satisfy Evidence. There is no dispatch capability here.
func Preview(ctx context.Context, env Environment, in Intent) (Proposal, error) {
	if env.ClientID == "" || env.AccountID == "" || len(env.Country) != 2 {
		return Proposal{}, ErrAccess
	}
	if err := env.Store.CheckReports(ctx, env.Scope); err != nil {
		return Proposal{}, err
	}
	grants := RequiredGrants(in.Target)
	for _, g := range grants {
		if !slices.Contains(env.Grants, g) {
			if in.Target == edit.Playlist && g == "playlists.write" {
				return Proposal{}, ErrReadOnly
			}
			return Proposal{}, ErrAccess
		}
	}
	var before music.Snapshot
	if in.Target == edit.Playlist {
		if in.PlaylistID == "" {
			return Proposal{}, &Impossible{"missing target playlist"}
		}
		s, err := env.Evidence.Playlist(ctx, in.PlaylistID)
		if err != nil {
			return Proposal{}, err
		}
		if s.ID != in.PlaylistID || s.OwnerID == "" || s.Name == "" || s.Visibility == "" {
			return Proposal{}, ErrEvidence
		}
		if in.PlaylistName != "" && !strings.EqualFold(in.PlaylistName, s.Name) {
			return Proposal{}, ErrRenamed
		}
		if s.OwnerID != env.AccountID {
			return Proposal{}, ErrReadOnly
		}
		before = s
	}
	p, err := in.Plan(before)
	if err != nil {
		return Proposal{}, &Impossible{err.Error()}
	}
	if p.Target != in.Target || !before.Equal(p.Before) {
		return Proposal{}, ErrEvidence
	}
	if err := p.Validate(); err != nil {
		return Proposal{}, &Impossible{err.Error()}
	}
	if err := env.Policy.Check(in.Command, p); err != nil {
		return Proposal{}, err
	}
	if err := env.checkChanges(ctx, p); err != nil {
		return Proposal{}, err
	}
	payload := Payload{Version: 1, Scope: env.Scope, Country: env.Country, Grants: grants, Command: in.Command, Inputs: in.Inputs, Positions: in.Positions, Duplicates: in.Duplicates, Report: in.Report, Plan: p}
	if len(p.Changes) == 0 || p.Target == edit.Playlist && before.Equal(p.After) {
		payload.Plan.Changes = nil
		payload.Plan.Requests = nil
		return Proposal{Payload: payload}, nil
	}
	var nonce [32]byte
	rand.Read(nonce[:])
	payload.Nonce = hex.EncodeToString(nonce[:])
	payload.Expires = env.Now().UTC().Add(30 * time.Minute)
	data, err := json.Marshal(payload)
	if err != nil {
		return Proposal{}, err
	}
	id := Digest(data)
	if err := env.Store.InsertProposal(ctx, env.Scope, id, data); err != nil {
		return Proposal{}, err
	}
	return env.Store.Load(ctx, env.Scope, id)
}

func (env Environment) checkChanges(ctx context.Context, p edit.PlanResult) error {
	membership := map[string][]music.ResourceKey{}
	// Only surviving slots need an exact catalog read. Ignore metadata
	// supplied by the source, including other playlists and piped rows.
	tracks := map[music.ResourceKey]*music.Track{}
	var unsafe []string
	input := 0
	skipped := map[int]bool{}
	for _, s := range p.Skips {
		skipped[s.Input] = true
	}
	for i := range p.Changes {
		c := &p.Changes[i]
		switch c.Op {
		case edit.OpAdd:
			input++
			for skipped[input] {
				input++
			}
			if tracks[c.Ref] == nil {
				if env.Evidence == nil {
					return ErrEvidence
				}
				t, err := env.Evidence.Eligibility(ctx, c.Ref)
				if err != nil {
					return err
				}
				if t.ResourceKey() != c.Ref {
					return ErrEvidence
				}
				tracks[c.Ref] = &t
			}
			c.Track = tracks[c.Ref]
			if c.Track.Region != env.Country || c.Track.Availability != music.Available {
				reason := "unknown"
				if c.Track.Region == env.Country && c.Track.Availability == music.Unavailable {
					reason = "unavailable"
				}
				unsafe = append(unsafe, fmt.Sprintf("input %d track %q streaming eligibility %s in %s", input, c.Ref.ID, reason, env.Country))
			}
		case edit.OpSave, edit.OpUnsave:
			refs, ok := membership[c.Ref.Type]
			if !ok {
				var err error
				refs, err = env.Evidence.Favorites(ctx, strings.TrimSuffix(c.Ref.Type, "s"))
				if err != nil {
					return err
				}
				membership[c.Ref.Type] = refs
			}
			if slices.Contains(refs, c.Ref) != (c.Op == edit.OpUnsave) {
				return &Impossible{"membership does not match planned change"}
			}
		}
	}
	if len(unsafe) > 0 {
		return &Impossible{strings.Join(unsafe, ", ")}
	}
	if len(tracks) > 0 {
		for _, request := range p.Requests {
			for i, slot := range request.Slots {
				if slot.Addition > 0 {
					request.After.Entries[i].Track = p.Changes[slot.Addition-1].Track
				}
			}
		}
		copy(p.After.Entries, p.Requests[len(p.Requests)-1].After.Entries)
	}
	return nil
}
