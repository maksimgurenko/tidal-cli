package cli

import (
	"fmt"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (in Input) ReplaceIntent(ref Ref) review.Intent {
	track, _ := ParseRef(in.Value("with"), "track")
	pair := edit.Replacement{Position: in.Int("position"), Entry: music.ItemID(in.Value("entry")), With: music.Track{ID: music.TrackID(track.ID)}}
	intent := review.Intent{
		Command: in.Path, Target: edit.Playlist, PlaylistID: ref.PlaylistID(), PlaylistName: ref.Name,
		Duplicates: "keep", Inputs: []music.ResourceKey{pair.With.ResourceKey()},
		Plan: func(s music.Snapshot) (edit.PlanResult, error) {
			return edit.Replace(s, []edit.Replacement{pair})
		},
	}
	if pair.Position != 0 {
		intent.Positions = []int{pair.Position}
	}
	return intent
}

func replacementFailure(p review.Proposal, n int) string {
	if n < 2 || n > len(p.Plan.Changes) {
		return ""
	}
	add, remove := p.Plan.Changes[n-2], p.Plan.Changes[n-1]
	bound := p.Progress.Bindings[n-1]
	if add.Op != edit.OpAdd || remove.Op != edit.OpRemove || add.BeforeEntryID != remove.EntryID || bound == "" {
		return ""
	}
	return fmt.Sprintf(" Inspect both entries in playlist %s, new %s and original %s. No cleanup was attempted.", Quote(string(p.Plan.Before.ID)), Quote(string(bound)), Quote(string(remove.EntryID)))
}
