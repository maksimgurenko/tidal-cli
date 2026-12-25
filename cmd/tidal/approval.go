package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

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
			e := freshEvidence(rt, client, me)
			e.Catalog = func(ctx context.Context) (library.Reader, error) {
				app, country, err := catalog(ctx, rt, p)
				if err != nil {
					return nil, err
				}
				if country != me.Country {
					return nil, review.ErrEvidence
				}
				app.Transport = uncachedReads{app.Transport}
				return tidal.Reader{Client: app, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}, nil
			}
			return review.Observation{AccountID: me.AccountID, Country: me.Country, Grants: me.Grants, Evidence: e, Writer: tidal.NewWriter(rt.BaseURL, sign)}, nil
		}}
}

func approvalError(p review.Proposal, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, review.ErrUnverified) {
		return cli.Fail(8, "UNVERIFIED", "Outcome uncertain. Inspect with tidal proposal show "+cli.Quote(p.ID)+".")
	}
	if p.Progress.Attempted() {
		return cli.Fail(7, "PARTIAL", "Application stopped. Inspect with tidal proposal show "+cli.Quote(p.ID)+".")
	}
	if errors.Is(err, review.ErrStale) {
		return cli.Fail(5, "CONFLICT", "Reviewed state or rights changed. Preview again.")
	}
	if errors.Is(err, library.ErrIdentity) || errors.Is(err, library.ErrNotFound) {
		return cli.Fail(1, "INCOMPLETE", "Unable to confirm the reviewed state. Preview again.")
	}
	return cli.PreviewError(readError(err), "")
}
