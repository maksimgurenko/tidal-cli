package tidal

import (
	"context"
	"strings"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

type MixReader struct {
	Reader
	AccountID music.AccountID
}

func (r MixReader) Binding() string { return r.Reader.Binding() + "|" + string(r.AccountID) }

func (r MixReader) ReadPage(ctx context.Context, q library.Query, link string) (library.Page, error) {
	// Only the playlist item endpoint accepts countryCode.
	if strings.HasPrefix(q.Path, "/v2/user") {
		r.Country = ""
		return r.Reader.ReadPage(ctx, q, link)
	}
	p, err := r.Reader.ReadPage(ctx, q, link)
	for _, row := range p.Rows {
		if row.Track == nil {
			return library.Page{}, library.ErrPage
		}
	}
	return p, err
}
