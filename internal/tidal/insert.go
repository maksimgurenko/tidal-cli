package tidal

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (w writer) playlistPost(path string, payload any) (review.Prepared, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return &prepared{w, review.Request{Path: path, Method: http.MethodPost, Body: string(b), Key: rand.Text()}}, nil
}

func (w writer) prepareCreate(s edit.Settings) (review.Prepared, error) {
	if s.Name == nil || *s.Name == "" || s.Description == nil || s.Visibility == nil || (*s.Visibility != "PUBLIC" && *s.Visibility != "UNLISTED") {
		return nil, review.ErrUnusable
	}
	return w.playlistPost("/v2/playlists", map[string]any{"data": map[string]any{"type": music.Playlists, "attributes": map[string]string{"name": *s.Name, "description": *s.Description, "accessType": *s.Visibility}}})
}

func (w writer) prepareAdd(id music.PlaylistID, changes []edit.Change) (review.Prepared, error) {
	first := changes[0]
	meta := map[string]string{"onDuplicates": "FAIL"}
	if first.KeepDuplicates {
		meta["onDuplicates"] = "ADD"
	}
	if anchor := string(first.BeforeEntryID); anchor != "" {
		if utf8.RuneCountInString(anchor) > 36 {
			return nil, review.ErrUnusable
		}
		meta["positionBefore"] = anchor
	}
	var data []map[string]string
	for _, c := range changes {
		if c.Op != edit.OpAdd || c.Ref.Type != music.Tracks || c.Ref.ID == "" || c.BeforeEntryID != first.BeforeEntryID || c.KeepDuplicates != first.KeepDuplicates {
			return nil, review.ErrUnusable
		}
		data = append(data, map[string]string{"type": music.Tracks, "id": c.Ref.ID})
	}
	return w.playlistPost("/v2/playlists/"+url.PathEscape(string(id))+"/relationships/items", map[string]any{"data": data, "meta": meta})
}

func playlistReply(path string, body io.Reader, reply review.Response) (review.Response, error) {
	create := path == "/v2/playlists"
	if create && reply.Status != http.StatusCreated || !create && reply.Status != http.StatusOK {
		return reply, nil
	}
	var doc struct {
		Data json.RawMessage
		Meta struct {
			Skipped []struct {
				music.ResourceKey
				Reason string
			}
		}
		Errors []json.RawMessage
	}
	dec := json.NewDecoder(io.LimitReader(body, 1<<20))
	if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF || len(doc.Errors) > 0 {
		return reply, review.ErrUnverified
	}
	if create {
		var obj object
		if json.Unmarshal(doc.Data, &obj) != nil || obj.Type != music.Playlists || obj.ID == "" || obj.ID == "." || obj.ID == ".." || strings.ContainsAny(obj.ID, "/\\") {
			return reply, review.ErrUnverified
		}
		reply.Creation = &review.Creation{ID: obj.ID, Link: "https://tidal.com/playlist/" + url.PathEscape(obj.ID)}
		return reply, nil
	}
	var added []object
	if json.Unmarshal(doc.Data, &added) != nil || added == nil {
		return reply, review.ErrUnverified
	}
	reply.Added = make([]review.Added, len(added))
	for i, obj := range added {
		reply.Added[i] = review.Added{Ref: obj.ResourceKey, ItemID: obj.Meta.ItemID}
	}
	for _, s := range doc.Meta.Skipped {
		reply.Skipped = append(reply.Skipped, review.Skipped{Ref: s.ResourceKey, Reason: s.Reason})
	}
	return reply, nil
}
