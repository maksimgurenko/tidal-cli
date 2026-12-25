package tidal

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (w writer) prepareFavorite(c edit.Change) (review.Prepared, error) {
	kind := c.Ref.Type
	switch kind {
	case music.Tracks, music.Albums, music.Artists, music.Playlists:
	default:
		return nil, review.ErrUnusable
	}
	if c.Ref.ID == "" {
		return nil, review.ErrUnusable
	}
	path := "/v2/userCollection" + strings.ToUpper(kind[:1]) + kind[1:] + "/me/relationships/items"
	method := http.MethodPost
	if c.Op == edit.OpUnsave {
		method = http.MethodDelete
	}
	body, err := json.Marshal(map[string]any{"data": []map[string]string{{"id": c.Ref.ID, "type": kind}}})
	if err != nil {
		return nil, err
	}
	return &prepared{w, review.Request{Path: path, Method: method, Body: string(body), Key: rand.Text()}}, nil
}
