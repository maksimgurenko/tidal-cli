package main

import (
	"context"
	"errors"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/review"
	"tidal-cli/internal/store"
)

func init() { register("playlist remove", removePreview) }

func reviewPolicy(g cli.Gates) review.Policy {
	return review.Policy{Require: g.Require, MaxEntries: g.MaxEntries, MaxRequests: g.MaxRequests}
}

func removePreview(ctx context.Context, rt *runtime, in cli.Input) error {
	ref, _ := cli.ParseRef(in.Args[0], "playlist")
	return previewIntent(ctx, rt, in, ref, in.RemoveIntent, "playlists.read")
}

// Call after consuming any piped inputs. Only the persisted ID crosses
// from preview to decision. A different process may decide in the meantime.
func runPreview(ctx context.Context, rt *runtime, in cli.Input, build func(*store.Profile) (review.Proposal, error)) error {
	db, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	p, err := build(db)
	if err = errors.Join(err, db.Close()); err != nil {
		return err
	}
	decision, err := in.Decide(ctx, p)
	if err != nil || decision == "" {
		return err
	}
	next := cli.Input{Path: "proposal " + decision, Args: []string{p.ID}, Streams: in.Streams}
	if err := rt.Gates.Check(next); err != nil {
		return err
	}
	if decision == "reject" {
		return report(ctx, rt, next)
	}
	if decision == "approve" {
		return approve(ctx, rt, next)
	}
	return nil
}

func previewIntent(ctx context.Context, rt *runtime, in cli.Input, ref cli.Ref, intent func(cli.Ref) review.Intent, grants ...string) error {
	return runPreview(ctx, rt, in, func(p *store.Profile) (review.Proposal, error) {
		if ref.Name != "" {
			grants = append(grants, "collection.read")
		}
		env, evidence, err := previewEnvironment(ctx, rt, p, grants...)
		if err != nil {
			return review.Proposal{}, err
		}
		target, err := resolvePlaylist(ctx, evidence, ref)
		if err != nil {
			return review.Proposal{}, err
		}
		result, err := review.Preview(ctx, env, intent(target))
		return result, cli.PreviewError(readError(err), target.ID)
	})
}

func previewEnvironment(ctx context.Context, rt *runtime, p *store.Profile, grants ...string) (review.Environment, library.Evidence, error) {
	scope, err := p.ActiveScope(ctx)
	if err == nil {
		err = p.CheckReports(ctx, scope)
	}
	if err != nil {
		return review.Environment{}, library.Evidence{}, cli.PreviewError(sessionError(err), "")
	}
	evidence, me, err := writeEvidence(ctx, rt, p, grants...)
	if err != nil {
		return review.Environment{}, library.Evidence{}, err
	}
	client, _, _, err := p.AppSettings(ctx)
	if err != nil {
		return review.Environment{}, library.Evidence{}, sessionError(err)
	}
	env := review.Environment{Scope: review.Scope{ClientID: client, AccountID: me.AccountID}, Country: me.Country, Grants: me.Grants, Now: rt.Now, Policy: reviewPolicy(rt.Gates), Store: p, Evidence: evidence}
	return env, evidence, nil
}

func resolvePlaylist(ctx context.Context, evidence library.Evidence, ref cli.Ref) (cli.Ref, error) {
	if ref.Name != "" {
		matches, err := evidence.Named(ctx, ref.Name)
		if err != nil {
			return cli.Ref{}, cli.PreviewError(readError(err), "")
		}
		match, err := cli.ResolvePlaylist(ref.Name, matches)
		if err != nil {
			return cli.Ref{}, err
		}
		ref.ID = match.Key.ID
	}
	return ref, nil
}
