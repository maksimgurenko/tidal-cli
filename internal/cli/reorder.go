package cli

import (
	"strconv"
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (in Input) ReorderIntent(ref Ref, shuffle func(int, func(int, int))) review.Intent {
	intent := review.Intent{Command: in.Path, Target: edit.Playlist, PlaylistID: ref.PlaylistID(), PlaylistName: ref.Name}
	switch in.Path {
	case "playlist move":
		for _, v := range strings.Split(in.Value("positions"), ",") {
			pos, _ := strconv.Atoi(v)
			intent.Positions = append(intent.Positions, pos)
		}
		intent.Plan = func(s music.Snapshot) (edit.PlanResult, error) {
			return edit.Move(s, intent.Positions, in.Int("before"))
		}
	case "playlist sort":
		intent.Plan = func(s music.Snapshot) (edit.PlanResult, error) { return edit.Sort(s, in.Value("order")) }
	case "playlist shuffle":
		intent.Plan = func(s music.Snapshot) (edit.PlanResult, error) {
			positions := edit.TrackPositions(s)
			shuffle(len(positions), func(i, j int) { positions[i], positions[j] = positions[j], positions[i] })
			return edit.ArrangeTracks(s, positions)
		}
	}
	return intent
}
