package cli

import (
	"fmt"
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
	if i.Path == "playlist find" {
		ref, _ := ParseRef(i.Args[0], "track")
		return music.TrackID(ref.ID)
	}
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

// ResolvePlaylist chooses a target only after the caller supplied the complete
// exact-name match set from Personal.Named.
func ResolvePlaylist(name string, matches []library.Resource) (library.Resource, error) {
	switch len(matches) {
	case 0:
		return library.Resource{}, Fail(4, "NOT_FOUND", "No playlist named "+Quote(name)+". Check tidal playlist list --all.")
	case 1:
		return matches[0], nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s matches %d playlists. Rerun with an ID.", Quote(name), len(matches))
	for _, m := range matches {
		size := "unknown size"
		if m.EntryCount != nil {
			size = fmt.Sprintf("%d entries", *m.EntryCount)
		} else if m.TrackCount != nil {
			size = fmt.Sprintf("%d tracks", *m.TrackCount)
		}
		fmt.Fprintf(&b, "  %s %s owner %s (%s) %s.", Quote(m.Key.ID), Quote(m.Name), Quote(m.Owner), Quote(m.OwnerID), size)
	}
	return library.Resource{}, Fail(4, "AMBIGUOUS", b.String())
}

func (i Input) MembershipKeys() []music.ResourceKey {
	keys := make([]music.ResourceKey, len(i.Args))
	for n, arg := range i.Args {
		ref, _ := ParseRef(arg, "")
		keys[n] = music.ResourceKey{Type: ref.Kind + "s", ID: ref.ID}
	}
	return keys
}
