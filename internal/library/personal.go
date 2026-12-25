package library

import (
	"context"
	"net/url"
	"strings"

	"tidal-cli/internal/music"
)

// Personal binds a renewable reader to the verified owner of the session.
type Personal struct {
	Reader
	AccountID music.AccountID
}

func (p Personal) Binding() string { return p.Reader.Binding() + "|personal|" + string(p.AccountID) }

// Collection reads raw saved references, including any owned playlists.
// Playlist scope filtering applies only to the personal playlist directory.
func (p Personal) Collection(ctx context.Context, kind string, opt Options) (Result, error) {
	q := Query{Source: "collection:" + kind, Include: []string{"items"}}
	switch kind {
	case "track":
		q.Include = append(q.Include, "items.artists", "items.albums", "items.usageRules")
	case "album":
		q.Include = append(q.Include, "items.artists")
	case "artist":
	case "playlist":
		q.Include = append(q.Include, "items.owners")
		q.Params = url.Values{"collectionView": {"FLAT"}}
	default:
		return Result{}, ErrPage
	}
	q.Path = "/v2/userCollection" + strings.ToUpper(kind[:1]) + kind[1:] + "s/me/relationships/items"
	return Read(ctx, typedDirectory{p, kind + "s", false}, q, opt)
}

type typedDirectory struct {
	Personal
	kind  string
	owned bool
}

func (d typedDirectory) ReadPage(ctx context.Context, q Query, link string) (Page, error) {
	page, err := d.Personal.ReadPage(ctx, q, link)
	if err != nil {
		return Page{}, err
	}
	for i, row := range page.Rows {
		if row.Key.Type != d.kind || row.Key.ID == "" || row.Key.ID == "." || row.Key.ID == ".." {
			return Page{}, ErrPage
		}
		if d.owned {
			if row.OwnerID != "" && row.OwnerID != string(d.AccountID) {
				return Page{}, ErrPage
			}
			page.Rows[i].OwnerID = string(d.AccountID)
		}
	}
	return page, nil
}

func (p Personal) owned(ctx context.Context, opt Options, name string) (Result, error) {
	q := Query{Source: "owned", Path: "/v2/playlists", Params: url.Values{"filter[owners.id]": {"me"}}, Include: []string{"owners"}}
	q.Filter = name
	q.Match = nameContains(name)
	return Read(ctx, typedDirectory{p, music.Playlists, true}, q, opt)
}

// Owned starts a fresh traversal. Keep duplicates visible for write checks.
func (p Personal) Owned(ctx context.Context) ([]Resource, error) {
	result, err := p.owned(ctx, Options{All: true}, "")
	if err != nil {
		return nil, err
	}
	return result.Rows, nil
}

func (p Personal) Favorites(ctx context.Context, kind string) ([]Resource, error) {
	result, err := p.Collection(ctx, kind, Options{All: true})
	if err != nil {
		return nil, err
	}
	return result.Rows, nil
}

// Recompute the union before slicing so deduplication spans cursor boundaries.
// Read binds the offset to the digest of the entire ordered directory.
type directoryPage struct {
	Personal
	scope string
}

func (d directoryPage) ReadPage(ctx context.Context, q Query, link string) (Page, error) {
	if link != "" || d.AccountID == "" {
		return Page{}, ErrCursor
	}
	var page Page
	seen := map[string]bool{}
	add := func(row Resource) {
		if !seen[row.Key.ID] {
			page.Rows = append(page.Rows, row)
			seen[row.Key.ID] = true
		}
	}
	if d.scope != "saved" {
		owned, err := d.owned(ctx, Options{All: true}, "")
		for _, r := range owned.Rows {
			add(r)
		}
		if err != nil {
			if owned.Pages == 0 {
				return Page{}, err
			}
			page.NextError = err
			return page, nil
		}
	}
	saved, err := d.Collection(ctx, "playlist", Options{All: true})
	if err != nil && saved.Pages == 0 && len(page.Rows) == 0 {
		return Page{}, err
	}
	for _, r := range saved.Rows {
		if seen[r.Key.ID] {
			continue
		}
		if r.OwnerID == "" {
			return Page{}, ErrPage
		}
		if r.OwnerID != string(d.AccountID) {
			add(r)
		}
	}
	page.NextError = err
	return page, nil
}

func nameContains(name string) func(Resource) bool {
	if name == "" {
		return nil
	}
	needle := strings.ToLower(name)
	return func(r Resource) bool { return strings.Contains(strings.ToLower(r.Name), needle) }
}

func (p Personal) Playlists(ctx context.Context, scope, name string, opt Options) (Result, error) {
	if scope == "" {
		scope = "all"
	}
	if scope == "owned" {
		return p.owned(ctx, opt, name)
	}
	if scope != "all" && scope != "saved" {
		return Result{}, ErrPage
	}
	q := Query{Source: "playlists:" + scope, Filter: name}
	q.Match = nameContains(name)
	return Read(ctx, directoryPage{p, scope}, q, opt)
}

// Named returns all exact candidates. Unknown names preclude a unique match.
func (p Personal) Named(ctx context.Context, name string) ([]Resource, error) {
	all, err := p.Playlists(ctx, "all", "", Options{All: true})
	if err != nil {
		return nil, err
	}
	var matches []Resource
	for _, r := range all.Rows {
		if r.Name == "" {
			return nil, ErrPage
		}
		if strings.EqualFold(r.Name, name) {
			matches = append(matches, r)
		}
	}
	return matches, nil
}

// Listed pins owned reads to the personal reader and saved public references
// to the app. Metadata came from the directory, so no ID probe is needed.
func (p Personal) Listed(row Resource, app Reader) Playlist {
	if row.OwnerID == string(p.AccountID) {
		return Playlist{Metadata: row, reader: p, personal: true}
	}
	return Playlist{Metadata: row, reader: app}
}

// Membership reads each distinct collection to exhaustion once. A failed
// traversal cannot be interpreted as evidence of absence.
func (p Personal) Membership(ctx context.Context, keys []music.ResourceKey) ([]bool, error) {
	loaded := map[string]bool{}
	saved := map[music.ResourceKey]bool{}
	result := make([]bool, len(keys))
	for i, key := range keys {
		if !loaded[key.Type] {
			rows, err := p.Favorites(ctx, strings.TrimSuffix(key.Type, "s"))
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				saved[row.Key] = true
			}
			loaded[key.Type] = true
		}
		result[i] = saved[key]
	}
	return result, nil
}
