package tidal

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (w writer) prepareDetails(id music.PlaylistID, changes []edit.Change) (review.Prepared, error) {
	if len(changes) != 1 || id == "" {
		return nil, review.ErrUnusable
	}
	wire := review.Request{Path: "/v2/playlists/" + url.PathEscape(string(id)), Key: rand.Text()}
	switch changes[0].Op {
	case edit.OpDelete:
		wire.Method = http.MethodDelete
	case edit.OpEdit:
		s := changes[0].Settings
		if s == (edit.Settings{}) {
			return nil, review.ErrUnusable
		}
		attrs := struct {
			Name        *string `json:"name,omitempty"`
			Description *string `json:"description,omitempty"`
			AccessType  *string `json:"accessType,omitempty"`
		}{s.Name, s.Description, s.Visibility}
		body, err := json.Marshal(map[string]any{"data": map[string]any{"id": id, "type": music.Playlists, "attributes": attrs}})
		if err != nil {
			return nil, err
		}
		wire.Method, wire.Body = http.MethodPatch, string(body)
	default:
		return nil, review.ErrUnusable
	}
	return &prepared{w, wire}, nil
}
