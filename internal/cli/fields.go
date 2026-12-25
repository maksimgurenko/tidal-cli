package cli

import (
	"encoding/json"
	"slices"
	"strings"

	"tidal-cli/internal/music"
)

const trackFields = "title version artists artistIds album albumId releaseDate duration bpm key scale explicit popularity isrc quality moods region availability alternatives"

func resourceFields(kind string) string {
	const common = "id type link "
	switch kind {
	case "track":
		return common + trackFields
	case "artist":
		return common + "name"
	case "album":
		return common + "title artists artistIds edition releaseDate"
	case "playlist":
		return common + "name description owner ownerId playlistType visibility trackCount entryCount duration"
	}
	return ""
}

func (i Input) selectable() []string {
	track := resourceFields("track")
	switch i.Path {
	case "collection check":
		return []string{"input", "type", "id", "saved"}
	case "collection list":
		return strings.Fields(resourceFields(i.Args[0]))
	case "show", "similar":
		var common []string
		for n, arg := range i.Args {
			ref, _ := ParseRef(arg, "")
			fields := strings.Fields(resourceFields(ref.Kind))
			if n == 0 {
				common = fields
			} else {
				common = slices.DeleteFunc(common, func(s string) bool { return !slices.Contains(fields, s) })
			}
		}
		if i.Path == "similar" {
			return append(common, "seeds")
		}
		return append(common, "input", "resolved", "reason")
	case "playlist entries", "playlist find":
		return strings.Fields(track + " position entryId playlistId accessLimitation")
	case "playlist list":
		return strings.Fields(resourceFields("playlist"))
	case "artist releases":
		return strings.Fields(resourceFields("album"))
	case "select":
		return strings.Fields(track + " sources")
	case "radio":
		return strings.Fields(track + " stationId seeds")
	case "recommend":
		return strings.Fields(track + " seeds")
	case "mix tracks":
		return strings.Fields(track + " mixId")
	case "album tracks", "analyze coverage":
		return strings.Fields(track)
	}
	return strings.Fields(resourceFields(strings.TrimPrefix(i.Path, "search ")))
}

func init() {
	for _, c := range commands {
		if slices.Contains(strings.Fields(c.options), "fields") {
			RegisterValidator(c.path, validateFields)
		}
	}
}

func validateFields(i Input) error {
	if !i.Has("fields") {
		return nil
	}
	allowed := i.selectable()
	for _, name := range strings.Split(i.Value("fields"), ",") {
		if !slices.Contains(allowed, name) {
			return i.syntax("INVALID_VALUE", "Invalid --fields for this command.")
		}
	}
	return nil
}

func known[T ~string](value T) any {
	if value == "" {
		return nil
	}
	return string(value)
}

func artistFields(credits []music.ArtistCredit) ([]any, []any) {
	var artists, ids []any
	if credits != nil {
		artists, ids = make([]any, len(credits)), make([]any, len(credits))
		for i, a := range credits {
			artists[i], ids[i] = known(a.Name), known(a.ID)
		}
	}
	return artists, ids
}

func availabilityValue(a music.Availability) any {
	switch a {
	case music.Available:
		return "available"
	case music.Unavailable:
		return "unavailable"
	default:
		return nil
	}
}

// TrackRow maps only public fields. Preserve optional arrays, exact decimals,
// and the one-to-one alignment between artist names and identifiers.
func TrackRow(t music.Track) Row {
	artists, ids := artistFields(t.Artists)
	var seconds any
	if t.Duration != nil {
		seconds = t.Duration.Seconds()
	}
	return Row{
		"type": "track", "id": known(t.ID), "link": known(t.Link), "title": known(t.Title), "version": known(t.Version),
		"artists": artists, "artistIds": ids, "album": known(t.Album), "albumId": known(t.AlbumID), "releaseDate": known(t.ReleaseDate),
		"duration": seconds, "bpm": number(string(t.BPM)), "key": known(t.Key), "scale": known(t.Scale), "explicit": t.Explicit,
		"popularity": number(string(t.Popularity)), "isrc": known(t.ISRC), "quality": t.Quality, "moods": t.Moods, "region": known(t.Region),
		"availability": availabilityValue(t.Availability), "alternatives": t.Alternatives,
	}
}

func number(s string) any {
	if s == "" {
		return nil
	}
	whole, fraction, point := strings.Cut(s, ".")
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if point && fraction != "" {
		whole += "." + fraction
	}
	return json.Number(whole)
}
