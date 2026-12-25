package cli

import (
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (in Input) DetailsIntent(ref Ref) review.Intent {
	intent := review.Intent{Command: in.Path, Target: edit.Playlist, PlaylistID: ref.PlaylistID(), PlaylistName: ref.Name}
	switch in.Path {
	case "playlist clear":
		intent.Plan = edit.Clear
	case "playlist delete":
		intent.Plan = edit.Delete
	case "playlist edit":
		var settings edit.Settings
		if in.Has("name") {
			settings.Name = new(in.Value("name"))
		}
		if in.Has("description") {
			settings.Description = new(in.Value("description"))
		}
		if in.Has("visibility") {
			settings.Visibility = new(strings.ToUpper(in.Value("visibility")))
		}
		intent.Plan = func(s music.Snapshot) (edit.PlanResult, error) { return edit.Details(s, settings) }
	}
	return intent
}
