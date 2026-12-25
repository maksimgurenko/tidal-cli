package review

import (
	"context"
	"time"

	"tidal-cli/internal/music"
)

// Progress is journal data, never part of the digested Payload. Record the
// affected numbers as Unverified in the same commit as the in-flight marker.
type Progress struct {
	Attempts                              []Attempt
	VerifiedRevision                      string
	ApprovedAt                            time.Time
	Bindings                              map[int]music.ItemID
	Verified, Failed, Pending, Unverified []int
	Differences                           []Difference
	Created                               *Creation
}

type Difference struct {
	Field    string `json:"field"`
	Expected any    `json:"expected"`
	Observed any    `json:"observed"`
}

type Creation struct {
	ID   string `json:"id"`
	Link string `json:"link"`
}

func (p *Progress) Attempted() bool {
	return p != nil && len(p.Verified)+len(p.Failed)+len(p.Unverified) > 0
}

func (p *Progress) Valid(count int) bool {
	seen := make([]bool, count)
	n := 0
	for _, group := range [][]int{p.Verified, p.Failed, p.Pending, p.Unverified} {
		for _, i := range group {
			if i < 1 || i > count || seen[i-1] {
				return false
			}
			seen[i-1] = true
			n++
		}
	}
	return n == count
}

type Summary struct {
	ID, State string
	Deadline  time.Time
}

type Reports interface {
	Summaries(context.Context, Scope) ([]Summary, error)
	Load(context.Context, Scope, string) (Proposal, error)
	CloseProposal(context.Context, Scope, string, string, string) error
}

// Active markers have already been reconciled under the profile lock.
func expire(ctx context.Context, db Reports, scope Scope, r *Summary, now time.Time) error {
	if (r.State == "pending" || r.State == "recoverable") && !now.Before(r.Deadline) {
		if err := db.CloseProposal(ctx, scope, r.ID, r.State, "expired"); err != nil {
			return err
		}
		r.State = "expired"
	}
	return nil
}

func List(ctx context.Context, db Reports, scope Scope, now time.Time) ([]Summary, error) {
	rows, err := db.Summaries(ctx, scope)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if err := expire(ctx, db, scope, &rows[i], now); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func Inspect(ctx context.Context, db Reports, scope Scope, id string, now time.Time) (Proposal, error) {
	p, err := db.Load(ctx, scope, id)
	if err != nil {
		return Proposal{}, err
	}
	r := p.Summary()
	if err := expire(ctx, db, scope, &r, now); err != nil {
		return Proposal{}, err
	}
	if r.State != p.State {
		return db.Load(ctx, scope, id)
	}
	return p, nil
}

func (p Proposal) Summary() Summary { return Summary{p.ID, p.State, p.Deadline} }

func Reject(ctx context.Context, db Reports, scope Scope, id string, now time.Time) (Proposal, error) {
	p, err := Inspect(ctx, db, scope, id, now)
	if err != nil {
		return Proposal{}, err
	}
	if p.State != "pending" {
		return Proposal{}, ErrUnusable
	}
	if err := db.CloseProposal(ctx, scope, id, "pending", "rejected"); err != nil {
		return Proposal{}, err
	}
	return db.Load(ctx, scope, id)
}

// Delivery may clear an inspection barrier only for a complete show.
// Ordinary results may discard only successful or never-attempted closures.
func (p Proposal) Delivery(show bool) (remove, inspect bool) {
	switch p.State {
	case "pending":
		return false, false
	case "unverified", "recoverable":
		return false, show
	case "verified", "rejected":
		return true, false
	case "expired", "stopped", "stale", "failed", "partial":
		return show || !p.Progress.Attempted(), false
	}
	return false, false
}
