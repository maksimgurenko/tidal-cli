package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func init() {
	register("proposal retry", func(ctx context.Context, rt *runtime, in cli.Input) error {
		return applyProposal(ctx, rt, in, in.Args[0], review.Retry)
	})
}

// Share the same lock, cumulative outcome and delivery rules with approval.
func applyProposal(ctx context.Context, rt *runtime, in cli.Input, id string, action func(context.Context, review.Approval, string) (review.Proposal, error)) error {
	db, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	p, err := action(ctx, approval(rt, db), id)
	err = errors.Join(err, db.Close())
	if !p.Progress.Attempted() {
		return approvalError(p, err)
	}
	if deliveryErr := in.Deliver(cli.ApplicationResult(p)); deliveryErr != nil {
		return deliveryErr
	}
	if err != nil {
		return approvalError(p, err)
	}
	return recordDelivery(context.WithoutCancel(ctx), p, false)
}
