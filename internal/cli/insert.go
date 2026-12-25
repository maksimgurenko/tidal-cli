package cli

import (
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (in Input) CreationSettings(name string) edit.Settings {
	desc, vis := in.Value("description"), strings.ToUpper(in.Value("visibility"))
	if vis == "" {
		vis = "UNLISTED"
	}
	return edit.Settings{Name: &name, Description: &desc, Visibility: &vis}
}

func (in Input) InsertIntent(ref Ref, ids []string) review.Intent {
	intent := review.Intent{Command: in.Path, Target: edit.Playlist, PlaylistID: ref.PlaylistID(), PlaylistName: ref.Name, Duplicates: in.Value("duplicates")}
	if intent.Duplicates == "" {
		intent.Duplicates = "skip"
	}
	keep := intent.Duplicates == "keep"
	var tracks []music.Track
	for _, id := range ids {
		t := music.Track{ID: music.TrackID(id)}
		tracks = append(tracks, t)
		intent.Inputs = append(intent.Inputs, t.ResourceKey())
	}
	if in.Path == "playlist create" {
		intent.Target = edit.NewPlaylist
		intent.Plan = func(music.Snapshot) (edit.PlanResult, error) {
			return edit.Create(in.CreationSettings(in.Args[0]), tracks, keep)
		}
	} else if in.Path == "playlist rotate" {
		intent.Positions = in.ProtectedPositions()
		intent.Plan = func(s music.Snapshot) (edit.PlanResult, error) {
			return edit.Rotate(s, tracks, in.Int("max-size"), intent.Positions, keep)
		}
	} else {
		intent.Plan = func(s music.Snapshot) (edit.PlanResult, error) {
			at := len(s.Entries) + 1
			if in.Has("at") {
				at = in.Int("at")
			}
			return edit.Add(s, tracks, at, keep)
		}
	}
	return intent
}
