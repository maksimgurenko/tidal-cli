package cli

import (
	"strconv"
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/review"
)

func (in Input) DedupeIntent(ref Ref) review.Intent {
	return review.Intent{Command: in.Path, Target: edit.Playlist, PlaylistID: ref.PlaylistID(), PlaylistName: ref.Name, Plan: edit.Dedupe}
}

func (in Input) ProtectedPositions() []int {
	var positions []int
	if in.Has("protect") {
		for _, value := range strings.Split(in.Value("protect"), ",") {
			pos, _ := strconv.Atoi(value)
			positions = append(positions, pos)
		}
	}
	return positions
}
