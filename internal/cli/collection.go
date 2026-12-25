package cli

import (
	"context"
	"slices"
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

// Planning and review share one pair of complete, matched reads per kind.
// Approval and verification each build fresh evidence independently.
func NewCollectionSnapshot(e library.Evidence) review.LiveEvidence {
	return collectionSnapshot{e, map[string][]music.ResourceKey{}}
}

type collectionSnapshot struct {
	library.Evidence
	refs map[string][]music.ResourceKey
}

func (s collectionSnapshot) Favorites(ctx context.Context, kind string) ([]music.ResourceKey, error) {
	if refs, ok := s.refs[kind]; ok {
		return refs, nil
	}
	refs, err := s.Evidence.Favorites(ctx, kind)
	if err == nil {
		s.refs[kind] = refs
	}
	return refs, err
}

func collectionLabel(r library.Resource) string {
	label := r.Name
	if r.Title != "" {
		label = r.Title
	}
	if r.Edition != "" {
		label += " (" + r.Edition + ")"
	}
	if r.Key.Type == music.Playlists && r.OwnerID != "" {
		label += " · owner " + r.OwnerID
	}
	return label
}

// Resolve names separately from saved references. Never substitute another
// recording, even if a track is unavailable for streaming.
func (in Input) CollectionIntent(ctx context.Context, readers library.PlaylistReaders, evidence review.Evidence) (review.Intent, error) {
	keys := in.MembershipKeys()
	inputs := make([]edit.Favorite, len(keys))
	resolved := map[music.ResourceKey]edit.Favorite{}
	for i, key := range keys {
		if _, ok := resolved[key]; !ok {
			r, err := library.Resolve(ctx, readers, key, PlaylistRoute(in.Args[i]))
			if err != nil {
				return review.Intent{}, err
			}

			refs, err := evidence.Favorites(ctx, strings.TrimSuffix(key.Type, "s"))
			if err != nil {
				return review.Intent{}, err
			}
			resolved[key] = edit.Favorite{Ref: key, Label: collectionLabel(r), Saved: slices.Contains(refs, key)}
		}
		inputs[i] = resolved[key]
	}
	op := edit.OpSave
	if in.Path == "collection remove" {
		op = edit.OpUnsave
	}
	return review.Intent{Command: in.Path, Target: edit.Collection, Inputs: keys, Duplicates: "skip", Plan: func(music.Snapshot) (edit.PlanResult, error) { return edit.PlanFavorites(op, inputs) }}, nil
}
