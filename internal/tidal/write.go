package tidal

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

type signer func(*http.Request, string) error

type writer struct {
	origin string
	signer signer
}

func NewWriter(origin string, s signer) review.Writer {
	return writer{origin, s}
}

type prepared struct {
	writer
	wire review.Request
}

func (p *prepared) Request() review.Request { return p.wire }

func (w writer) Prepare(id music.PlaylistID, changes []edit.Change) (review.Prepared, error) {
	if w.signer == nil || len(changes) == 0 || len(changes) > edit.MaxBatch {
		return nil, review.ErrUnusable
	}
	if (changes[0].Op == edit.OpSave || changes[0].Op == edit.OpUnsave) && id == "" && len(changes) == 1 {
		return w.prepareFavorite(changes[0])
	}
	if changes[0].Op == edit.OpCreate && id == "" && len(changes) == 1 {
		return w.prepareCreate(changes[0].Settings)
	}
	if id == "" || id == "." || id == ".." || strings.ContainsAny(string(id), "/\\") {
		return nil, review.ErrUnusable
	}
	switch changes[0].Op {
	case edit.OpEdit, edit.OpDelete:
		return w.prepareDetails(id, changes)
	case edit.OpMove:
		return w.prepareMove(id, changes)
	case edit.OpAdd:
		return w.prepareAdd(id, changes)
	}
	type meta struct {
		ItemID music.ItemID `json:"itemId"`
	}
	type item struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Meta meta   `json:"meta"`
	}
	var payload struct {
		Data []item `json:"data"`
	}
	for _, c := range changes {
		if c.Op != edit.OpRemove || c.Ref.ID == "" || (c.Ref.Type != music.Tracks && c.Ref.Type != music.Videos) || c.EntryID == "" || utf8.RuneCountInString(string(c.EntryID)) > 36 {
			return nil, review.ErrUnusable
		}
		payload.Data = append(payload.Data, item{c.Ref.ID, c.Ref.Type, meta{c.EntryID}})
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	wire := review.Request{Method: http.MethodDelete, Path: "/v2/playlists/" + url.PathEscape(string(id)) + "/relationships/items", Body: string(body), Key: rand.Text()}
	return &prepared{w, wire}, nil
}

func (p *prepared) Send(ctx context.Context, step review.AuthorizedStep) (review.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, p.wire.Method, p.origin+p.wire.Path, strings.NewReader(p.wire.Body))
	if err != nil {
		return review.Response{}, review.ErrUnusable
	}
	r.URL.RawQuery = p.wire.Query
	r.GetBody = nil
	r.Header.Set("Content-Type", "application/vnd.api+json")
	r.Header.Set("Accept", "application/vnd.api+json")
	r.Header.Set("Idempotency-Key", p.wire.Key)
	grant := "playlists.write"
	if strings.HasPrefix(p.wire.Path, "/v2/userCollection") {
		grant = "collection.write"
	}
	if err := p.signer(r, grant); err != nil {
		return review.Response{}, err
	}
	// A fresh, direct HTTP/1.1 connection has no stale pooled connection
	// to retry. RoundTrip never follows redirects, even for keyed requests.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	tr := &http.Transport{Protocols: protocols, DisableKeepAlives: true}
	if err := step.Consume(p.wire); err != nil {
		return review.Response{}, err
	}
	res, err := tr.RoundTrip(r)
	if err != nil {
		return review.Response{}, review.ErrUnverified
	}
	defer res.Body.Close()
	reply := review.Response{Status: res.StatusCode}
	switch res.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests:
		reply.Refused = true
	}
	if p.wire.Method == http.MethodPost {
		return playlistReply(p.wire.Path, res.Body, reply)
	}
	return reply, nil
}
