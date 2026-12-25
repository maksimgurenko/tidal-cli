package cli

import (
	"strings"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

func (r Ref) PlaylistID() music.PlaylistID { return music.PlaylistID(r.ID) }

// PlaylistRoute takes a validated direct reference in its original spelling.
func PlaylistRoute(raw string) library.PlaylistRoute {
	scheme, _, typed := strings.Cut(raw, ":")
	if typed && strings.EqualFold(scheme, "https") {
		return library.PublicPlaylist
	}
	return library.PlaylistByID
}

func (i Input) EntryTrack() music.TrackID {
	if !i.Has("track") {
		return ""
	}
	ref, _ := ParseRef(i.Value("track"), "track")
	return music.TrackID(ref.ID)
}

func entryRow(r library.Resource) Row {
	row := ResourceRow(r)
	if r.Key.Type != music.Tracks {
		if r.Key.Type != music.Videos {
			row["type"] = r.Key.Type
		}
		row["title"] = known(r.Title)
		row["duration"] = nil
		if r.Duration != nil {
			row["duration"] = r.Duration.Seconds()
		}
	}
	row["playlistId"], row["entryId"], row["position"] = known(r.PlaylistID), known(r.ItemID), r.Position
	row["accessLimitation"] = known(r.AccessLimitation)
	return row
}
