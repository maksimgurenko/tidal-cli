package library

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"time"

	"tidal-cli/internal/music"
)

// Reader has no write capability. The argument after Query is an
// opaque next link supplied by a previous page, empty for the initial read.
type Reader interface {
	Binding() string
	ReadPage(context.Context, Query, string) (Page, error)
}

// Path is relative to the trusted origin, including /v2/. Relationship
// selects a nested collection on the initial resource (e.g. searchResults).
// Filter binds any additional local match criteria to the continuation.
type Query struct {
	Source, Path, Relationship, Filter string
	Params                             url.Values
	Include                            []string
	Match                              func(Resource) bool `json:"-"`
}

type Resource struct {
	Seeds                                              []string
	StationID                                          string
	PlaylistID                                         music.PlaylistID
	MixType, MixID                                     string
	Key                                                music.ResourceKey
	Suggestion                                         string
	Position                                           int
	ItemID                                             music.ItemID
	AccessLimitation                                   string
	Track                                              *music.Track
	Name, Title, Link, Edition, ReleaseDate            string
	Artists                                            []music.ArtistCredit
	Description                                        *string
	Owner, OwnerID, PlaylistType, Visibility, Revision string
	TrackCount, EntryCount                             *int
	Duration                                           *time.Duration
}

type Options struct {
	Limit  int
	Cursor string
	All    bool
}

type Page struct {
	NextSource bool // Next begins another resource with an independent revision.
	ParentID   string
	NextError  error // Invalid link after otherwise usable rows.
	Rows       []Resource
	Next       string
	Revision   string
}

type Issue struct{ Input, Reason string }
type Result struct {
	Rows     []Resource
	Next     string
	Complete bool
	Issues   []Issue
	Pages    int
}

var (
	ErrCursor   = errors.New("Invalid continuation. Repeat the same inputs, filters and limit.")
	ErrPage     = errors.New("Missing or inconsistent response page.")
	ErrLoop     = errors.New("Repeated page link.")
	ErrAccess   = errors.New("Read access denied.")
	ErrNotFound = errors.New("Resource not found.")
)

type continuation struct {
	Link           string
	Offset, Before int
	Revision       string
	PageHash       string
	Seen           []string `json:",omitempty"` // Short link digests for fully consumed pages only.
	Digest         string
}

func encode(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c continuation) token(binding [32]byte) string {
	c.Digest = ""
	c.Digest = digest(append(binding[:], encode(c)...))
	return base64.RawURLEncoding.EncodeToString(encode(c))
}

// Read retrieves one source in order. On any failure the error is non-nil.
// Partial rows are for inspection only. Required reads use ReadAll.
func Read(ctx context.Context, r Reader, q Query, opt Options) (out Result, err error) {
	if opt.Limit < 0 || opt.All && (opt.Cursor != "" || opt.Limit != 0) {
		return out, ErrCursor
	}
	if opt.Limit == 0 {
		opt.Limit = 20
	}
	binding := sha256.Sum256(encode([]any{r.Binding(), q, opt.Limit}))
	var c continuation
	if opt.Cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(opt.Cursor)
		if e != nil || json.Unmarshal(b, &c) != nil || c.Before < 0 || c.Offset < 0 {
			return out, ErrCursor
		}
		if c.token(binding) != opt.Cursor {
			return out, ErrCursor
		}
	}
	resume := true
	defer func() {
		if err != nil {
			out.Issues = []Issue{{q.Source, err.Error()}}
			if resume && (c.Link != "" || c.Offset != 0) {
				out.Next = c.token(binding)
			}
		}
	}()
	seen := make(map[string]bool, len(c.Seen))
	for _, id := range c.Seen {
		seen[id] = true
	}
	pageID := func(link string) string { return digest([]byte(link))[:16] }
	for {
		if err = ctx.Err(); err != nil {
			return out, err
		}

		p, e := r.ReadPage(ctx, q, c.Link)
		if e != nil {
			return out, e
		}
		if c.Offset > 0 && (c.Offset >= len(p.Rows) || digest(encode(p.Rows)) != c.PageHash) {
			if p.NextError != nil {
				// A recomputed partial directory cannot validate an old offset.
				resume = false
				return out, p.NextError
			}
			return out, ErrPage
		}
		if c.Revision != "" && c.Revision != p.Revision {
			return out, ErrPage
		}
		resume = false
		out.Pages++
		c.Revision = p.Revision
		for i := c.Offset; i < len(p.Rows); i++ {
			row := p.Rows[i]
			row.Position = c.Before + i + 1
			if q.Match == nil || q.Match(row) {
				out.Rows = append(out.Rows, row)
			}
			if !opt.All && len(out.Rows) == opt.Limit && i+1 < len(p.Rows) {
				if p.NextError != nil {
					return out, p.NextError
				}
				c.Offset = i + 1
				c.PageHash = digest(encode(p.Rows))
				out.Next = c.token(binding)
				out.Complete = true
				return out, nil
			}
		}
		if p.NextError != nil {
			return out, p.NextError
		}
		if p.Next == "" {
			out.Complete = true
			return out, nil
		}
		id := pageID(c.Link)
		seen[id] = true
		if !opt.All {
			c.Seen = append(c.Seen, id)
		}
		if seen[pageID(p.Next)] {
			return out, ErrLoop
		}
		resume = true
		c.Link = p.Next
		if p.NextSource {
			c.Revision = ""
		}
		c.Before += len(p.Rows)
		c.Offset = 0
		c.PageHash = ""
		if !opt.All && len(out.Rows) == opt.Limit {
			out.Next = c.token(binding)
			out.Complete = true
			return out, nil
		}
	}
}

func ReadAll(ctx context.Context, r Reader, q Query) ([]Resource, error) {
	result, err := Read(ctx, r, q, Options{All: true})
	if err != nil {
		return nil, err
	}
	return result.Rows, nil
}
