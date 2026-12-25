package main

import (
	"context"
	"encoding/json"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() {
	register("proposal approve", approve)
}

func approve(ctx context.Context, rt *runtime, in cli.Input) error {
	return applyProposal(ctx, rt, in, in.Args[0], review.Approve)
}

func approval(rt *runtime, p *store.Profile) review.Approval {
	return review.Approval{Store: p, Now: rt.Now, Policy: reviewPolicy(rt.Gates),
		Local: func(s review.Scope) error { return account(rt, p).LocalGrant(s.ClientID, s.AccountID) },
		Live: func(ctx context.Context) (review.Observation, error) {
			// Inspect effective grants ourselves so an explicit reduction remains
			// distinguishable from an unexplained access denial.
			client, me, sign, err := account(rt, p).ForApproval(ctx)
			if err != nil {
				return review.Observation{}, err
			}
			e := freshEvidence(rt, p, client, me)
			return review.Observation{AccountID: me.AccountID, Country: me.Country, Grants: me.Grants, Evidence: e, Writer: tidal.NewWriter(rt.BaseURL, sign)}, nil
		}}
}

func approvalError(p review.Proposal, err error) error {
	if err == nil {
		return nil
	}
	if p.Progress.Attempted() {
		if diagnostic := cli.ApplicationResult(p).Diagnostic; diagnostic != nil {
			return diagnostic
		}
	}
	if errors.Is(err, review.ErrStale) {
		message := "Reviewed state or rights changed."
		if p.Progress != nil && len(p.Progress.Differences) > 0 {
			if data, e := json.Marshal(p.Progress.Differences); e == nil {
				message += " Differences " + string(data) + "."
			}
		}
		return cli.Fail(5, "STALE", message+" No writes. Preview again.")
	}
	if errors.Is(err, library.ErrIdentity) || errors.Is(err, library.ErrNotFound) {
		return cli.Fail(1, "INCOMPLETE", "Unable to confirm the reviewed state. Preview again.")
	}
	return cli.PreviewError(readError(err), "")
}
