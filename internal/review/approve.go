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
	p, err := a.lookup(ctx, id)
	if err != nil {
		return Proposal{}, err
	}
	if p.State != "pending" {
		return Proposal{}, ErrUnusable
	}
	return a.advance(ctx, p)
}

// Retry may resume an inspected checkpoint. Uncertain attempts only allow
// reconciliation, even when readback resolves them with work remaining.
func Retry(ctx context.Context, a Approval, id string) (Proposal, error) {
	p, err := a.lookup(ctx, id)
	if err != nil {
		return Proposal{}, err
	}
	switch p.State {
	case "recoverable":
		return a.advance(ctx, p)
	case "unverified":
		if p.Progress == nil || !p.Progress.Valid(len(p.Plan.Changes)) || len(p.Progress.Unverified) == 0 || p.MissingCreationID() {
			return p, ErrUnverified
		}
		attempted := p.Plan.Changes[p.Progress.Unverified[0]-1]
		if a.Policy.readback(attempted.Op) != nil || a.Local(p.Scope) != nil {
			return p, ErrUnverified
		}
		return a.reconcile(ctx, p)
	default:
		return Proposal{}, ErrUnusable
	}
}

func (a Approval) lookup(ctx context.Context, id string) (Proposal, error) {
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
	return a.Store.Load(ctx, s, id)
}

func (a Approval) authorize(p Proposal) error {
	if err := a.Policy.Check(p.Command, p.Plan); err != nil {
		return err
	}
	return a.Local(p.Scope)
}

// Called directly for the checkpoint just committed in this same invocation.
// Such a checkpoint already carries the inspection barrier in case of a crash.
func (a Approval) advance(ctx context.Context, p Proposal) (Proposal, error) {
	if !p.canAdvance() {
		return Proposal{}, ErrUnusable
	}
	if err := a.authorize(p); err != nil {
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
			if c.Number != next || c.Request != i+1 || !c.Valid() {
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
	if p.State != "recoverable" || !boundary || len(g.Failed)+len(g.Unverified) != 0 || len(g.Pending) == 0 || len(g.Verified)+len(g.Pending) != next-1 || !p.Deadline.Equal(g.ApprovedAt.Add(time.Hour)) {
		return false
	}
	// Never trust a checkpoint that puts an attempted change back in the queue.
	for _, attempt := range g.Attempts {
		for _, n := range attempt.Changes {
			if n < 1 || n > len(g.Verified) {
				return false
			}
		}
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
