package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
)

func init() {
	register("proposal list", report)
	register("proposal show", report)
	register("proposal reject", report)
	register("auth logout", logout)
}

func logout(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	err = account(rt, p).Logout(ctx, p.Purge)
	if err = errors.Join(err, p.Close()); err != nil {
		return cli.PreviewError(sessionError(err), "")
	}
	return cli.DeliverSession(in, session.Identity{})
}

func report(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	var r review.Proposal
	var rows []review.Summary
	s, err := p.ActiveScope(ctx)
	if err == nil {
		switch {
		case s.AccountID == "" && in.Path == "proposal list":
			err = session.ErrSignIn
		case s.AccountID == "":
			err = review.ErrUnusable
		case in.Path == "proposal list":
			rows, err = review.List(ctx, p, s, rt.Now())
		case in.Path == "proposal reject":
			r, err = review.Reject(ctx, p, s, in.Args[0], rt.Now())
		case in.Path == "proposal show":
			r, err = review.Inspect(ctx, p, s, in.Args[0], rt.Now())
		}
	}
	if err = errors.Join(err, p.Close()); err != nil {
		return cli.PreviewError(sessionError(err), "")
	}
	if in.Path == "proposal list" {
		return in.Deliver(cli.ProposalRows(rows))
	}
	show := in.Path == "proposal show"
	var result cli.Result
	if show {
		result = cli.ShowResult(r)
	} else {
		result = cli.ProposalRows([]review.Summary{r.Summary()})
		result.Status = "rejected"
	}
	if err := in.Deliver(result); err != nil {
		return err
	}
	return recordDelivery(ctx, r, show)
}

func recordDelivery(ctx context.Context, r review.Proposal, show bool) error {
	if remove, inspect := r.Delivery(show); !remove && !inspect {
		return nil
	}
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	err = errors.Join(p.Delivered(ctx, r, show), p.Close())
	if errors.Is(err, review.ErrUnusable) {
		return cli.Fail(1, "REPORT_CHANGED", "Report changed during delivery. Inspect again with tidal proposal show "+cli.Quote(r.ID)+".")
	}
	return sessionError(err)
}
