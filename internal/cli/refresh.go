package cli

import (
	"context"
	"fmt"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

// Use the same pair of matching reads for ranking and preview. Approval
// constructs fresh evidence and has no access to the recommendation reader.
func NewRefreshSnapshot(e library.Evidence, before music.Snapshot) review.LiveEvidence {
	return refreshEvidence{e, before}
}

type refreshEvidence struct {
	library.Evidence
	before music.Snapshot
}

func (e refreshEvidence) Playlist(_ context.Context, id music.PlaylistID) (music.Snapshot, error) {
	if id != e.before.ID {
		return music.Snapshot{}, review.ErrEvidence
	}
	return e.before, nil
}

func (in Input) RefreshIntent(ctx context.Context, evidence library.Evidence, ref Ref, before music.Snapshot, country string) (review.Intent, error) {
	count := in.Int("count")
	positions, err := edit.RefreshPositions(before, in.ProtectedPositions(), count)
	if err != nil {
		return review.Intent{}, &review.Impossible{Reason: err.Error()}
	}

	// Protected and restricted tracks still seed the ranking and are
	// excluded from its results along with all other current track IDs.
	var seeds []music.TrackID
	for _, e := range before.Entries {
		if e.Resource.Type == music.Tracks {
			seeds = append(seeds, music.TrackID(e.Resource.ID))
		}
	}
	app, err := evidence.Catalog(ctx)
	if err != nil {
		return review.Intent{}, err
	}
	ranked, err := library.RankRecommendations(ctx, app, seeds, nil)
	if err != nil {
		return review.Intent{}, err
	}
	if !ranked.Complete {
		return review.Intent{}, review.ErrEvidence
	}
	intent := review.Intent{Command: in.Path, Target: edit.Playlist, PlaylistID: ref.PlaylistID(), PlaylistName: ref.Name, Duplicates: "skip", Positions: positions}
	var pairs []edit.Replacement
	for _, row := range ranked.Rows {
		if row.Track.Availability != music.Available || row.Track.Region != country {
			continue
		}
		pairs = append(pairs, edit.Replacement{Position: positions[len(pairs)], With: *row.Track})
		intent.Inputs = append(intent.Inputs, row.Key)
		if len(pairs) == count {
			break
		}
	}
	if len(pairs) < count {
		return review.Intent{}, &review.Impossible{Reason: fmt.Sprintf("refresh needs %d recommendations, only %d available", count, len(pairs))}
	}
	intent.Plan = func(s music.Snapshot) (edit.PlanResult, error) {
		return edit.Replace(s, pairs)
	}
	return intent, nil
}
