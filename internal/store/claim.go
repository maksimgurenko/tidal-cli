package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"tidal-cli/internal/review"
)

// Claim replaces either a pending decision or a verified checkpoint with
// checking in one autocommit. The profile lock spans subsequent live checks.
func (p *Profile) Claim(ctx context.Context, r review.Proposal, now time.Time) error {
	if r.State != "pending" && r.State != "recoverable" || r.Progress == nil || !r.Deadline.Equal(r.Progress.ApprovedAt.Add(time.Hour)) {
		return review.ErrUnusable
	}
	old := r.Deadline
	if r.State == "pending" {
		old = r.Expires
		if !now.Equal(r.Progress.ApprovedAt) {
			return review.ErrUnusable
		}
	}
	if !now.Before(old) {
		return review.ErrUnusable
	}
	return p.transition(ctx, r, old, "checking")
}

func (p *Profile) CloseCheck(ctx context.Context, r review.Proposal, state string) error {
	if r.State != "checking" || state != "stopped" && state != "stale" && state != "expired" {
		return review.ErrUnusable
	}
	return p.transition(ctx, r, r.Deadline, state)
}

func (p *Profile) transition(ctx context.Context, r review.Proposal, old time.Time, state string) error {
	if r.Progress == nil || !r.Progress.Valid(len(r.Plan.Changes)) {
		return review.ErrUnusable
	}
	raw, err := json.Marshal(r.Progress)
	if err != nil {
		return err
	}
	return oneProposal(p.db.ExecContext(ctx, `UPDATE proposals SET state=?,deadline=?,progress=?,inspection=0,revision=revision+1
 WHERE id=? AND client_id=? AND account_id=? AND revision=? AND state=? AND deadline=?
 AND (client_id,account_id) IN (SELECT client_id,account_id FROM app_settings JOIN personal_session USING(id))`,
		state, r.Deadline.Format(time.RFC3339Nano), string(raw), r.ID, r.ClientID, r.AccountID, r.Revision, r.State, old.Format(time.RFC3339Nano)))
}

// RecordStep extends the existing progress JSON atomically with each attempt.
// Older records decode with an empty attempt history.
func (p *Profile) RecordStep(ctx context.Context, r review.Proposal, state string) error {
	if r.Progress == nil || len(r.Progress.Attempts) == 0 {
		return review.ErrUnusable
	}
	a := r.Progress.Attempts[len(r.Progress.Attempts)-1]
	if a.Method == "" || a.Path == "" || a.Key == "" || a.At.IsZero() || len(a.Changes) == 0 {
		return review.ErrUnusable
	}
	switch {
	case state == "in-flight" && (r.State == "checking" || r.State == "in-flight"):
		if a.Unsent || !slices.Equal(a.Changes, r.Progress.Unverified) {
			return review.ErrUnusable
		}
	case r.State == "in-flight" && (state == "stopped" || state == "expired"):
		if !a.Unsent || len(r.Progress.Unverified) != 0 || !slices.Equal(a.Changes, r.Progress.Pending[:min(len(a.Changes), len(r.Progress.Pending))]) {
			return review.ErrUnusable
		}
	default:
		return review.ErrUnusable
	}
	return p.transition(ctx, r, r.Deadline, state)
}

// Checkpoint commits readback and disposition together. The inspection
// trigger covers interrupted checkpoints and every incomplete result.
func (p *Profile) Checkpoint(ctx context.Context, r review.Proposal, state string) error {
	g := r.Progress
	if (r.State != "in-flight" && r.State != "unverified") || !g.Attempted() {
		return review.ErrUnusable
	}
	if r.Disposition() != state {
		return review.ErrUnusable
	}
	return p.transition(ctx, r, r.Deadline, state)
}
