package tidal

import (
	"encoding/json"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

type attributes struct {
	Name, Username, Title, Version, ReleaseDate, Duration string
	Description                                           *string
	PlaylistType, AccessType, LastModifiedAt              string
	NumberOfItems, NumberOfTrackItems                     *int
	ExternalLinks                                         []struct {
		Href string
		Meta struct{ Type string }
	}
	BPM, Popularity        json.Number
	Explicit               *bool
	Key, KeyScale, ISRC    string
	MediaTags, ToneTags    []string
	CountryCode, ValidFrom string
	Subscription           []string
	Suggestions            []struct{ Query string }
}

type object struct {
	music.ResourceKey
	Attributes    attributes
	Relationships map[string]relationship
	Meta          struct {
		ItemID           music.ItemID
		AccessLimitation string
	}
}
type relationship struct {
	Data  json.RawMessage
	Links struct{ Next string }
}

func (rel relationship) objects() ([]object, error) {
	var rows []object
	if len(rel.Data) > 0 && rel.Data[0] == '{' {
		rows = make([]object, 1)
		if json.Unmarshal(rel.Data, &rows[0]) != nil {
			return nil, library.ErrPage
		}
	} else if json.Unmarshal(rel.Data, &rows) != nil || rows == nil {
		return nil, library.ErrPage
	}
	for _, row := range rows {
		if row.Type == "" || row.ID == "" {
			return nil, library.ErrPage
		}
	}
	return rows, nil
}

type included map[music.ResourceKey]object

func decodePage(body io.Reader, q library.Query, first bool, country string, now time.Time) (library.Page, error) {
	var doc struct {
		relationship
		Included []object
		Meta     struct{ Revision string }
		Errors   []json.RawMessage
	}
	var p library.Page
	dec := json.NewDecoder(body)
	if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF || len(doc.Errors) > 0 {
		return p, library.ErrPage
	}
	index := included{}
	for _, obj := range doc.Included {
		if obj.ID == "" || obj.Type == "" {
			return p, library.ErrPage
		}
		if prev, ok := index[obj.ResourceKey]; ok {
			if obj.Type == "usageRules" {
				obj.Attributes.Subscription = nil
			} else if !reflect.DeepEqual(prev, obj) {
				return p, library.ErrPage
			}
		}
		index[obj.ResourceKey] = obj
	}
	rows, err := doc.objects()
	if err != nil {
		return p, err
	}
	p.Next = doc.Links.Next
	p.Revision = doc.Meta.Revision
	if first && q.Relationship != "" && len(rows) > 0 {
		if len(rows) != 1 {
			return p, library.ErrPage
		}
		parent := rows[0]
		if (q.Path == "/v2/searchResults" || q.Path == "/v2/searchSuggestions") && parent.Type != strings.TrimPrefix(q.Path, "/v2/") {
			return p, library.ErrPage
		}
		p.ParentID = parent.ID
		for _, s := range parent.Attributes.Suggestions {
			if q.Relationship != "directHits" || s.Query == "" {
				return p, library.ErrPage
			}
			p.Rows = append(p.Rows, library.Resource{Suggestion: s.Query})
		}
		rel, ok := parent.Relationships[q.Relationship]
		if !ok && q.Relationship == "directHits" && parent.Attributes.Suggestions != nil {
			return p, nil
		}
		rows, err = rel.objects()
		if err != nil {
			return p, err
		}
		p.Next = rel.Links.Next
	}
	for _, row := range rows {
		if q.Path == "/v2/searchResults" && row.Type != q.Relationship ||
			q.Params.Has("filter[isrc]") && row.Type != music.Tracks {
			return p, library.ErrPage
		}
		p.Rows = append(p.Rows, index.hydrate(row, country, now))
	}
	return p, nil
}

func (index included) hydrate(row object, country string, now time.Time) library.Resource {
	detail, ok := index[row.ResourceKey]
	if !ok {
		detail = row
	}
	a := detail.Attributes
	res := library.Resource{
		Key:              row.ResourceKey,
		ItemID:           row.Meta.ItemID,
		AccessLimitation: row.Meta.AccessLimitation,
		Name:             a.Name,
		Title:            a.Title,
		Edition:          a.Version,
		ReleaseDate:      a.ReleaseDate,
		Duration:         duration(a.Duration),
		Description:      a.Description,
		Visibility:       a.AccessType,
		PlaylistType:     a.PlaylistType,
		TrackCount:       a.NumberOfTrackItems,
		EntryCount:       a.NumberOfItems,
		Revision:         a.LastModifiedAt,
	}
	for _, link := range a.ExternalLinks {
		if link.Meta.Type == "TIDAL_SHARING" || link.Meta.Type == "TIDAL_USER_SHARING" {
			res.Link = link.Href
			break
		}
	}
	if owners, _ := detail.Relationships["owners"].objects(); len(owners) == 1 && owners[0].Type == "users" {
		res.OwnerID = owners[0].ID
		res.Owner = index[owners[0].ResourceKey].Attributes.Username
	}
	if artists, err := detail.Relationships["artists"].objects(); err == nil {
		res.Artists = make([]music.ArtistCredit, 0, len(artists))
		for _, artist := range artists {
			res.Artists = append(res.Artists, music.ArtistCredit{ID: music.ArtistID(artist.ID), Name: index[artist.ResourceKey].Attributes.Name})
		}
	}
	if row.Type == music.Tracks {
		t := &music.Track{
			ID:          music.TrackID(row.ID),
			Title:       a.Title,
			Version:     a.Version,
			Artists:     res.Artists,
			ReleaseDate: a.ReleaseDate,
			Duration:    res.Duration,
			BPM:         music.BPM(a.BPM),
			Key:         a.Key,
			Scale:       a.KeyScale,
			Explicit:    a.Explicit,
			Popularity:  music.Popularity(a.Popularity),
			ISRC:        a.ISRC,
			Quality:     a.MediaTags,
			Moods:       a.ToneTags,
			Region:      country,
			Link:        res.Link,
		}
		if albums, _ := detail.Relationships["albums"].objects(); len(albums) > 0 {
			album := index[albums[0].ResourceKey].Attributes
			t.AlbumID = music.AlbumID(albums[0].ID)
			t.Album = album.Title
			if t.ReleaseDate == "" {
				t.ReleaseDate = album.ReleaseDate
			}
		}
		rel := detail.Relationships["usageRules"]
		if rules, err := rel.objects(); err == nil && rel.Links.Next == "" {
			t.Availability = index.availability(rules, country, now)
		}
		res.Track = t
	}
	return res
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func (index included) availability(rules []object, country string, now time.Time) music.Availability {
	result := music.UnknownAvailability
	for _, rule := range rules {
		if rule.Type != "usageRules" || country == "" {
			return music.UnknownAvailability
		}
		includedRule, ok := index[rule.ResourceKey]
		a := includedRule.Attributes
		if !ok || !countryCode.MatchString(a.CountryCode) {
			return music.UnknownAvailability
		}
		if a.CountryCode != country {
			continue
		}
		if a.Subscription == nil {
			return music.UnknownAvailability
		}
		if a.ValidFrom != "" {
			from, err := time.Parse(time.RFC3339, a.ValidFrom)
			if err != nil || now.Before(from) {
				return music.UnknownAvailability
			}
		}
		v := music.Unavailable
		if slices.Contains(a.Subscription, "STREAM") {
			v = music.Available
		}
		if result != music.UnknownAvailability && result != v {
			return music.UnknownAvailability
		}
		result = v
	}
	return result
}

var isoDuration = regexp.MustCompile(`^PT([0-9]+H)?([0-9]+M)?([0-9]+(\.[0-9]+)?S)?$`)

func duration(s string) *time.Duration {
	if !isoDuration.MatchString(s) {
		return nil
	}
	d, err := time.ParseDuration(strings.ToLower(s[2:]))
	if err != nil {
		return nil
	}
	return &d
}
