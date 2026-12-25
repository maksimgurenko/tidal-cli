package review

import (
	"context"
	"errors"
	"time"

	"tidal-cli/internal/edit"
)

var ErrStale = errors.New("reviewed conditions changed")

type ApprovalStore interface {
	Reports
	RecordStep(context.Context, Proposal, string) error
	Checkpoint(context.Context, Proposal, string) error
	ActiveScope(context.Context) (Scope, error)
	CheckReports(context.Context, Scope) error
	Claim(context.Context, Proposal, time.Time) error
	CloseCheck(context.Context, Proposal, string) error
}

// Caller holds the profile lock throughout. Local may check the keyring,
// but only Live may contact the issuer or the API.
type Approval struct {
	Store  ApprovalStore
	Policy Policy
	Now    func() time.Time
	Local  func(Scope) error
	Live   func(context.Context) (Observation, error)
}

func Approve(ctx context.Context, a Approval, id string) (Proposal, error) {
	return a.start(ctx, id, "pending")
}

// Resume only accepts inspected checkpoints. An uncertain retry must take
// a different, read-only path.
func Resume(ctx context.Context, a Approval, id string) (Proposal, error) {
	return a.start(ctx, id, "recoverable")
}

func (a Approval) start(ctx context.Context, id, state string) (Proposal, error) {
	s, err := a.Store.ActiveScope(ctx)
	if err != nil {
		return Proposal{}, err
	}
	if s.ClientID == "" || s.AccountID == "" {
		return Proposal{}, ErrAccess
	}
	if err := a.Store.CheckReports(ctx, s); err != nil {
		return Proposal{}, err
	}
	p, err := a.Store.Load(ctx, s, id)
	if err != nil {
		return Proposal{}, err
	}
	if p.State != state {
		return Proposal{}, ErrUnusable
	}
	return a.advance(ctx, p)
}

// Called directly for the checkpoint just committed in this same invocation.
// Such a checkpoint already carries the inspection barrier in case of a crash.
func (a Approval) advance(ctx context.Context, p Proposal) (Proposal, error) {
	if err := a.Policy.Check(p.Command, p.Plan); err != nil {
		return p, err
	}
	if p.Plan.Target == edit.Playlist {
		if err := a.Policy.Require("playlist entries"); err != nil {
			return p, err
		}
	}
	if !p.canAdvance() {
		return Proposal{}, ErrUnusable
	}
	if err := a.Local(p.Scope); err != nil {
		return p, err
	}
	now := a.Now().UTC()
	if !now.Before(p.Deadline) {
		if err := a.Store.CloseProposal(ctx, p.Scope, p.ID, p.State, "expired"); err != nil {
			return p, err
		}
		p.State = "expired"
		p.Revision++
		return p, ErrUnusable
	}
	before := p
	if p.State == "pending" {
		p.Progress = &Progress{ApprovedAt: now}
		for _, c := range p.Plan.Changes {
			p.Progress.Pending = append(p.Progress.Pending, c.Number)
		}
		p.Deadline = now.Add(time.Hour)
	}
	if err := ctx.Err(); err != nil {
		return before, err
	}
	if err := a.Store.Claim(ctx, p, now); err != nil {
		return before, err
	}
	p.State = "checking"
	p.Revision++
	writer, err := a.check(ctx, p)
	if err == nil {
		err = ctx.Err()
	}
	state := "stopped"
	switch {
	case errors.Is(err, ErrStale):
		state = "stale"
	case err != nil:
	case !a.Now().Before(p.Deadline):
		state = "expired"
		err = ErrUnusable
	case writer == nil: // Preflight only. The checking marker cannot authorize a later send.
		return p, nil
	default:
		return a.dispatch(ctx, p, writer)
	}
	if saveErr := a.Store.CloseCheck(context.WithoutCancel(ctx), p, state); saveErr != nil {
		return p, saveErr
	}
	p.State = state
	p.Revision++
	return p, err
}

// Validate frozen numbering without rerunning planning or batching.
func (p Proposal) canAdvance() bool {
	next := 1
	boundary := false
	for i, r := range p.Plan.Requests {
		if r.First != next || r.Last < next || r.Last > len(p.Plan.Changes) || r.Last-next+1 > edit.MaxBatch || len(r.Slots) != len(r.After.Entries) {
			return false
		}
		for ; next <= r.Last; next++ {
			c := p.Plan.Changes[next-1]
			if c.Number != next || c.Request != i+1 {
				return false
			}
		}
		if p.Progress != nil && r.Last == len(p.Progress.Verified) {
			boundary = true
		}
	}
	if next != len(p.Plan.Changes)+1 || next == 1 {
		return false
	}
	if p.State == "pending" {
		return p.Progress == nil
	}
	g := p.Progress
	if p.State != "recoverable" || !boundary || len(g.Pending) == 0 || len(g.Verified)+len(g.Pending) != next-1 || !p.Deadline.Equal(g.ApprovedAt.Add(time.Hour)) {
		return false
	}
	for i, n := range g.Verified {
		if n != i+1 {
			return false
		}
	}
	for i, n := range g.Pending {
		if n != len(g.Verified)+i+1 {
			return false
		}
	}
	return true
}
