package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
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
	closeErr := db.Close()
	err = errors.Join(err, closeErr)
	if !p.Progress.Attempted() {
		if err == nil {
			return cli.Fail(1, "INCOMPLETE", "No verified application report. Inspect the proposal.")
		}
		cause := approvalError(p, err)
		if remove, _ := p.Delivery(false); remove && closeErr == nil {
			return &cli.AfterDiagnostic{Cause: cause, Delivered: func() error { return recordDelivery(context.WithoutCancel(ctx), p, false) }}
		}
		return cause
	}
	result := cli.ApplicationResult(p)
	var rate tidal.RateLimitError
	if result.Diagnostic != nil && errors.As(err, &rate) {
		result.Diagnostic.Message += " " + rate.Error()
	}
	if deliveryErr := in.Deliver(result); deliveryErr != nil {
		return deliveryErr
	}
	if err != nil {
		return approvalError(p, err)
	}
	return recordDelivery(context.WithoutCancel(ctx), p, false)
}
