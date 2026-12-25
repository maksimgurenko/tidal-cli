package main

import (
	"context"
	"errors"
	"strings"

	"tidal-cli/internal/cli"
	"tidal-cli/internal/library"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

func init() {
	for _, path := range []string{"playlist list", "playlist find", "collection list", "collection check"} {
		register(path, personalRead)
	}
}

func personalLibrary(ctx context.Context, rt *runtime, p *store.Profile, grants ...string) (library.Personal, error) {
	client, me, err := personal(ctx, rt, p, grants...)
	if err != nil {
		return library.Personal{}, err
	}
	return library.Personal{Reader: tidal.Reader{Client: client, Country: me.Country, BaseURL: rt.BaseURL, Now: rt.Now}, AccountID: me.AccountID}, nil
}

func personalRead(ctx context.Context, rt *runtime, in cli.Input) error {
	p, err := store.Open(ctx)
	if err != nil {
		return sessionError(err)
	}
	scope := in.Value("scope")
	grants := []string{"collection.read"}
	if strings.HasPrefix(in.Path, "playlist ") {
		if scope == "owned" {
			grants = nil
		}
		if scope != "saved" {
			grants = append(grants, "playlists.read")
		}
	}
	user, err := personalLibrary(ctx, rt, p, grants...)
	if err != nil {
		return errors.Join(err, p.Close())
	}
	var out cli.Result
	switch in.Path {
	case "collection list":
		result, err := user.Collection(ctx, in.Args[0], in.PageOptions())
		return closeAndDeliverPage(p, in, in.Args[0], result, err)
	case "collection check":
		out, err = membership(ctx, in, user)
	case "playlist list":
		result, err := user.Playlists(ctx, scope, in.Value("name"), in.PageOptions())
		return closeAndDeliverPage(p, in, "playlist", result, err)
	default:
		client, country, catalogErr := catalog(ctx, rt, p)
		if catalogErr != nil {
			return errors.Join(catalogErr, p.Close())
		}
		out, err = findTrack(ctx, in, user, tidal.Reader{Client: client, Country: country, BaseURL: rt.BaseURL, Now: rt.Now})
	}
	if err = errors.Join(err, p.Close()); err != nil {
		return err
	}
	return in.Deliver(out)
}

func membership(ctx context.Context, in cli.Input, user library.Personal) (cli.Result, error) {
	keys := in.MembershipKeys()
	saved, err := user.Membership(ctx, keys)
	if err != nil {
		return cli.Result{}, readError(err)
	}
	out := cli.Result{Kind: "membership"}
	for i, key := range keys {
		out.Data = append(out.Data, cli.Row{"input": in.Args[i], "type": strings.TrimSuffix(key.Type, "s"), "id": key.ID, "saved": saved[i]})
	}
	return out, nil
}

func findTrack(ctx context.Context, in cli.Input, user library.Personal, app library.Reader) (cli.Result, error) {
	lists, err := user.Playlists(ctx, in.Value("scope"), "", library.Options{All: true})
	if err != nil {
		return cli.Result{}, readError(err)
	}
	track := in.EntryTrack()
	out := cli.Result{Kind: "entry", Columns: strings.Fields("playlistId position entryId id title accessLimitation")}
	for _, r := range lists.Rows {
		hits, err := library.Browse(ctx, user.Listed(r, app), track, library.Options{All: true})
		out.Data = append(out.Data, cli.PageResult("entry", hits).Data...)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return cli.Result{}, err
			}
			out.Issues = append(out.Issues, cli.Issue{Input: "playlist:" + r.Key.ID, Reason: r.Name + " · " + err.Error()})
			var rate tidal.RateLimitError
			if errors.As(err, &rate) {
				out.Diagnostic = &cli.Failure{Code: "RATE_LIMIT", Message: rate.Error()}
				break
			}
		}
	}
	return out, nil
}

func namedPlaylist(ctx context.Context, user library.Personal, name string) (library.Resource, error) {
	matches, err := user.Named(ctx, name)
	if err != nil {
		return library.Resource{}, readError(err)
	}
	return cli.ResolvePlaylist(name, matches)
}

// All renewable reads have finished before output can block on a pipe.
func closeAndDeliverPage(p *store.Profile, in cli.Input, kind string, result library.Result, err error) error {
	if closeErr := p.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return deliverPage(in, kind, result, err)
}
