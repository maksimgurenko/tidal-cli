package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func init() { register("playlist remove", removePreview) }

func reviewPolicy(g cli.Gates) review.Policy {
	return review.Policy{Require: g.Require, MaxEntries: g.MaxEntries, MaxRequests: g.MaxRequests}
}

func removePreview(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	result, err := previewRemoval(ctx, rt, p, in)
	if err = errors.Join(err, p.Close()); err != nil {
		return err
	}
	return in.Preview(cli.PreviewResult(result), nil)
}

func previewRemoval(ctx context.Context, rt *runtime, p *store.Profile, in cli.Input) (review.Proposal, error) {
	scope, err := p.ActiveScope(ctx)
	if err == nil {
		err = p.CheckReports(ctx, scope)
	}
	if err != nil {
		return review.Proposal{}, cli.PreviewError(sessionError(err), "")
	}
	ref, _ := cli.ParseRef(in.Args[0], "playlist")
	scopes := []string{"playlists.read"}
	if ref.Name != "" {
		scopes = append(scopes, "collection.read")
	}
	evidence, me, err := writeEvidence(ctx, rt, p, scopes...)
	if err != nil {
		return review.Proposal{}, err
	}
	client, _, _, err := p.AppSettings(ctx)
	if err != nil {
		return review.Proposal{}, sessionError(err)
	}
	env := review.Environment{Scope: review.Scope{ClientID: client, AccountID: me.AccountID}, Country: me.Country, Grants: me.Grants, Now: rt.Now, Policy: reviewPolicy(rt.Gates), Store: p, Evidence: evidence}
	if ref.Name != "" {
		matches, err := evidence.Named(ctx, ref.Name)
		if err != nil {
			return review.Proposal{}, cli.PreviewError(readError(err), "")
		}
		match, err := cli.ResolvePlaylist(ref.Name, matches)
		if err != nil {
			return review.Proposal{}, err
		}
		ref.ID = match.Key.ID
	}
	result, err := review.Preview(ctx, env, in.RemoveIntent(ref))
	return result, cli.PreviewError(readError(err), ref.ID)
}
