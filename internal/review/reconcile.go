package review

import (
	"context"
	"errors"
	"maps"
	"slices"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

var ErrIncomplete = errors.New("application incomplete")

// Disposition applies to a completed observation, before changing State.
// An uncertain retry can resolve evidence but can never reopen a send path.
func (p Proposal) Disposition() string {
	g := p.Progress
	switch {
	case len(g.Unverified) > 0:
		return "unverified"
	case len(g.Verified) == 0:
		return "failed"
	case len(g.Failed) > 0 || p.State == "unverified" && len(g.Pending) > 0:
		return "partial"
	case len(g.Pending) > 0:
		return "recoverable"
	default:
		return "verified"
	}
}

// MissingCreationID rules out even a read by name. Only the recorded reply
// can identify a newly created playlist.
func (p Proposal) MissingCreationID() bool {
	g := p.Progress
	if g == nil || len(g.Unverified) == 0 {
		return false
	}
	n := g.Unverified[0]
	if n < 1 || n > len(p.Plan.Changes) || p.Plan.Changes[n-1].Op != edit.OpCreate {
		return false
	}
	if len(g.Attempts) == 0 {
		return true
	}
	last := g.Attempts[len(g.Attempts)-1]
	return !last.Refused && (last.Creation == nil || last.Creation.ID == "")
}

// reconcile is also the entire read-only path after an uncertain send.
// Work on a copy so a failed commit cannot leak speculative progress.
func (a Approval) reconcile(ctx context.Context, p Proposal) (Proposal, error) {
	old := p
	g := *p.Progress
	if !g.Valid(len(p.Plan.Changes)) || len(g.Unverified) == 0 || len(g.Attempts) == 0 {
		return p, ErrUnverified
	}
	attempt := g.Attempts[len(g.Attempts)-1]
	n := g.Unverified[0]
	request := p.Plan.Changes[n-1].Request
	if request < 1 || request > len(p.Plan.Requests) {
		return p, ErrUnverified
	}
	r := p.Plan.Requests[request-1]
	for _, v := range g.Unverified {
		if v < r.First || v > r.Last {
			return p, ErrUnverified
		}
	}
	if attempt.Unsent || len(attempt.Changes) != r.Last-r.First+1 {
		return p, ErrUnverified
	}
	for i, v := range attempt.Changes {
		if v != r.First+i {
			return p, ErrUnverified
		}
	}
	g.Verified = slices.Clone(g.Verified)
	g.Failed = slices.Clone(g.Failed)
	g.Bindings = maps.Clone(g.Bindings)
	g.Differences = nil
	p.Progress = &g
	var readErr error
	missingID := p.MissingCreationID()
	if attempt.Refused {
		g.Failed = append(g.Failed, g.Unverified...)
		g.Unverified = nil
	} else if !missingID && ctx.Err() == nil {
		live, err := a.Live(ctx)
		if err == nil {
			err = p.checkAccess(live)
		}
		if err == nil {
			err = p.readback(ctx, live.Evidence, r, attempt.Response)
		}
		readErr = err
		var mismatch interface{ Difference() (string, any, any) }
		if errors.As(err, &mismatch) {
			p.drift(mismatch.Difference())
		}
		if err == nil {
			g.Verified = append(g.Verified, g.Unverified...)
			g.Unverified = nil
		}
	}
	if len(g.Unverified) > 0 && len(g.Differences) == 0 {
		g.Differences = old.Progress.Differences
	}
	slices.Sort(g.Verified)
	slices.Sort(g.Failed)
	state := p.Disposition()
	if err := a.Store.Checkpoint(context.WithoutCancel(ctx), p, state); err != nil {
		return old, ErrUnverified
	}
	p.State = state
	p.Revision++
	switch state {
	case "verified", "recoverable":
		return p, nil
	case "unverified":
		if readErr != nil {
			return p, errors.Join(ErrUnverified, readErr)
		}
		return p, ErrUnverified
	default:
		return p, ErrIncomplete
	}
}

type ownedReader interface {
	Owned(context.Context) ([]music.ResourceKey, error)
}

func (p Proposal) readback(ctx context.Context, e Evidence, r edit.Request, reply Response) error {
	g := p.Progress
	c := p.Plan.Changes[r.First-1]
	switch c.Op {
	case edit.OpDelete:
		reader, ok := e.(ownedReader)
		if !ok {
			return ErrEvidence
		}
		owned, err := reader.Owned(ctx)
		if err != nil {
			return err
		}
		for _, key := range owned {
			if key.Type != music.Playlists || key.ID == "" {
				return ErrEvidence
			}
			if key.ID == string(p.Plan.Before.ID) {
				return p.drift("owned."+key.ID, false, true)
			}
		}
		return nil
	case edit.OpSave, edit.OpUnsave:
		if len(reply.Skipped) == 0 {
			return p.membership(ctx, e, r.Last)
		}
		if c.Op != edit.OpSave || len(reply.Skipped) != 1 || reply.Skipped[0].Ref != c.Ref {
			return ErrEvidence
		}
		switch reply.Skipped[0].Reason {
		case "NOT_FOUND":
			if err := p.membership(ctx, e, r.First-1); err != nil {
				return err
			}
		case "ALREADY_PRESENT":
			if err := p.membership(ctx, e, r.Last); err != nil {
				return err
			}
		default:
			return ErrEvidence
		}
		g.Failed = append(g.Failed, c.Number)
		g.Unverified = nil
		return nil
	}
	want := r.After
	want.Revision = ""
	if p.Plan.Target == edit.NewPlaylist {
		creation := g.Created
		if c.Op == edit.OpCreate {
			creation = reply.Creation
		}
		if creation == nil || creation.ID == "" {
			return ErrEvidence
		}
		want.ID = music.PlaylistID(creation.ID)
	}
	got, err := e.Playlist(ctx, want.ID)
	if err != nil {
		return err
	}
	want.Entries = slices.Clone(want.Entries)
	for i, slot := range r.Slots {
		if slot.Addition > 0 && slot.Addition < r.First {
			id := g.Bindings[slot.Addition]
			if id == "" {
				return ErrEvidence
			}
			want.Entries[i].ItemID = id
		}
	}
	if c.Op == edit.OpRemove && r.First < r.Last && len(got.Entries) > len(want.Entries) {
		return p.partialRemoval(r, want, got)
	}
	if c.Op == edit.OpAdd {
		if err := p.additions(r, want, got, reply); err != nil {
			return err
		}
	} else if err := p.comparePlaylist(want, got); err != nil {
		return err
	}
	g.VerifiedRevision = got.Revision
	if c.Op == edit.OpCreate {
		created := *reply.Creation
		if got.Link != "" {
			created.Link = got.Link
		}
		g.Created = &created
	}
	return nil
}

// Credit an independently proven subset only when the complete sequence
// matches removal of precisely that subset. Presence alone cannot prove a
// refusal, so every remaining removal stays uncertain.
func (p Proposal) partialRemoval(r edit.Request, want, got music.Snapshot) error {
	before, err := p.expectedAfter(r.First - 1)
	if err != nil {
		return err
	}
	present := map[music.ItemID]bool{}
	for _, x := range got.Entries {
		present[x.ItemID] = true
	}
	removed := map[music.ItemID]bool{}
	var unknown, verified []int
	for _, c := range p.Plan.Changes[r.First-1 : r.Last] {
		if present[c.EntryID] {
			if slices.Contains(p.Progress.Verified, c.Number) {
				return p.drift("removed."+string(c.EntryID), true, false)
			}
			unknown = append(unknown, c.Number)
		} else {
			removed[c.EntryID] = true
			if slices.Contains(p.Progress.Unverified, c.Number) {
				verified = append(verified, c.Number)
			}
		}
	}
	p.drift("entryCount", len(want.Entries), len(got.Entries))
	want.Entries = slices.DeleteFunc(slices.Clone(before.Entries), func(x music.Occurrence) bool { return removed[x.ItemID] })
	if err := p.comparePlaylist(want, got); err != nil {
		return err
	}
	p.Progress.Verified = append(p.Progress.Verified, verified...)
	p.Progress.Unverified = unknown
	return ErrUnverified
}
