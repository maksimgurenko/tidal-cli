package library

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"tidal-cli/internal/music"
)

var ErrAmbiguousMix = errors.New("Multiple mixes match. Choose an ID from tidal mix list --all.")

var mixKinds = []struct{ kind, endpoint string }{
	{"daily", "userDailyMixes"},
	{"discovery", "userDiscoveryMixes"},
	{"new-release", "userNewReleaseMixes"},
}

// Treat the three personal playlist directories as one ordered source.
// A next link carries its directory so Read can resume at a kind boundary.
type mixDirectory struct{ Reader }

func (d mixDirectory) ReadPage(ctx context.Context, q Query, link string) (Page, error) {
	kind := q.Filter
	if link != "" {
		var ok bool
		kind, link, ok = strings.Cut(link, "|")
		if !ok || kind == "" || q.Filter != "" && q.Filter != kind {
			return Page{}, ErrCursor
		}
	}
	for i, m := range mixKinds {
		if kind != "" && m.kind != kind {
			continue
		}
		q.Path = "/v2/" + m.endpoint + "/me/relationships/items"
		p, err := d.Reader.ReadPage(ctx, q, link)
		if err != nil {
			return Page{}, err
		}
		for j, row := range p.Rows {
			if row.Key.Type != music.Playlists || row.Key.ID == "." || row.Key.ID == ".." {
				return Page{}, ErrPage
			}
			p.Rows[j].MixType = m.kind
		}
		if p.Next != "" {
			p.Next = m.kind + "|" + p.Next
		} else if q.Filter == "" && i+1 < len(mixKinds) {
			p.Next = mixKinds[i+1].kind + "|"
			p.NextSource = true
		}
		return p, nil
	}
	return Page{}, ErrCursor
}

func ListMixes(ctx context.Context, r Reader, opt Options) (Result, error) {
	return Read(ctx, mixDirectory{r}, Query{Source: "mix list", Include: []string{"items"}}, opt)
}

func resolveMix(ctx context.Context, r Reader, selector string) (string, error) {
	q := Query{Source: selector, Include: []string{"items"}}
	opt := Options{Limit: 1}
	q.Match = func(row Resource) bool { return row.Key.ID == selector }
	for _, m := range mixKinds {
		if selector == m.kind {
			q.Filter = m.kind
			q.Match = nil
			opt.Limit = 2
			break
		}
	}
	matches, err := Read(ctx, mixDirectory{r}, q, opt)
	if err != nil {
		return "", err
	}
	switch len(matches.Rows) {
	case 0:
		return "", ErrNotFound
	case 1:
		return matches.Rows[0].Key.ID, nil
	default:
		return "", ErrAmbiguousMix
	}
}

func MixTracks(ctx context.Context, r Reader, selector string, opt Options) (Result, error) {
	id, err := resolveMix(ctx, r, selector)
	if err != nil {
		return Result{}, err
	}
	q := Query{Source: selector, Path: "/v2/playlists/" + url.PathEscape(id) + "/relationships/items", Include: []string{"items", "items.artists", "items.albums", "items.usageRules"}}
	result, err := Read(ctx, r, q, opt)
	for i := range result.Rows {
		result.Rows[i].MixID = id
	}
	return result, err
}
