package tidal

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"unicode/utf8"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (w writer) prepareMove(id music.PlaylistID, changes []edit.Change) (review.Prepared, error) {
	if len(changes) != 1 {
		return nil, review.ErrUnusable
	}
	c := changes[0]
	if c.Op != edit.OpMove || c.Ref.ID == "" || (c.Ref.Type != music.Tracks && c.Ref.Type != music.Videos) || c.EntryID == "" || c.EntryID == c.BeforeEntryID || utf8.RuneCountInString(string(c.EntryID)) > 36 || utf8.RuneCountInString(string(c.BeforeEntryID)) > 36 {
		return nil, review.ErrUnusable
	}
	var payload struct {
		Data [1]struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Meta struct {
				ItemID music.ItemID `json:"itemId"`
			} `json:"meta"`
		} `json:"data"`
		Meta map[string]music.ItemID `json:"meta,omitempty"`
	}
	item := &payload.Data[0]
	item.ID, item.Type, item.Meta.ItemID = c.Ref.ID, c.Ref.Type, c.EntryID
	if c.BeforeEntryID != "" {
		payload.Meta = map[string]music.ItemID{"positionBefore": c.BeforeEntryID}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	wire := review.Request{Method: http.MethodPatch, Path: "/v2/playlists/" + url.PathEscape(string(id)) + "/relationships/items", Body: string(body), Key: rand.Text()}
	return &prepared{w, wire}, nil
}
