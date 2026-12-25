package store

import (
	"context"
	"encoding/json"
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
