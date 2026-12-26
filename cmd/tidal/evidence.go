package main

import (
	"context"
	"net/http"

	"tidal-cli/internal/library"
	"tidal-cli/internal/review"
	"tidal-cli/internal/session"
	"tidal-cli/internal/store"
	"tidal-cli/internal/tidal"
)

type uncachedReads struct{ http.RoundTripper }

func (r uncachedReads) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Cache-Control", "no-cache, no-store")
	return r.RoundTripper.RoundTrip(req)
}

// writeEvidence binds independent reads to the verified personal session
// under the caller's profile lock. It grants no authority to send a change.
func writeEvidence(ctx context.Context, rt *runtime, p *store.Profile, grants ...string) (library.Evidence, session.Identity, error) {
	client, me, err := personal(ctx, rt, p, grants...)
	if err != nil {
		return library.Evidence{}, session.Identity{}, err
	}
	return freshEvidence(rt, p, client, me), me, nil
}

func freshEvidence(rt *runtime, p *store.Profile, client *http.Client, me session.Identity) library.Evidence {
	fresh := *client
	fresh.Transport = uncachedReads{client.Transport}
	reader := tidal.Reader{Client: &fresh, Country: me.Country, BaseURL: rt.BaseURL, Now: rt.Now}
	e := library.Evidence{Personal: library.Personal{Reader: reader, AccountID: me.AccountID}}
	var cached library.Reader
	e.Catalog = func(ctx context.Context) (library.Reader, error) {
		if cached != nil {
			return cached, nil
		}
		app, country, err := catalog(ctx, rt, p)
		if err != nil {
			return nil, err
		}
		if country != me.Country {
			return nil, review.ErrEvidence
		}
		app.Transport = uncachedReads{app.Transport}
		cached = tidal.Reader{Client: app, Country: country, BaseURL: rt.BaseURL, Now: rt.Now}
		return cached, nil
	}
	return e
}
