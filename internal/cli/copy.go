package cli

import (
	"context"
	"strconv"
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (in Input) CopyIntent(ctx context.Context, evidence library.Evidence, dest Ref, refs []Ref) (review.Intent, error) {
	var sources []music.Snapshot
	type sourceKey struct {
		id    music.PlaylistID
		route library.PlaylistRoute
	}
	snapshots := map[sourceKey]music.Snapshot{}
	for i, src := range refs {
		key := sourceKey{src.PlaylistID(), PlaylistRoute(in.Args[i])}
		if src.Name != "" {
			matches, err := evidence.Named(ctx, src.Name)
			if err != nil {
				return review.Intent{}, err
			}
			match, err := ResolvePlaylist(src.Name, matches)
			if err != nil {
				return review.Intent{}, err
			}
			key.id = music.PlaylistID(match.Key.ID)
			if match.OwnerID == string(evidence.Personal.AccountID) {
				key.route = library.PersonalPlaylist
			} else {
				key.route = library.PublicPlaylist
			}
		}
		s, ok := snapshots[key]
		if !ok {
			var err error
			s, err = evidence.SourcePlaylist(ctx, key.id, key.route)
			if err != nil {
				return review.Intent{}, err
			}
			snapshots[key] = s
		}
		if src.Name != "" && !strings.EqualFold(src.Name, s.Name) {
			return review.Intent{}, review.ErrRenamed
		}
		sources = append(sources, s)
	}
	return in.copyIntent(dest, sources)
}

func (in Input) copyIntent(dest Ref, sources []music.Snapshot) (review.Intent, error) {
	intent := review.Intent{Command: in.Path, Target: edit.NewPlaylist, Duplicates: in.Value("duplicates")}
	faithful := in.Path == "playlist duplicate"
	if faithful {
		intent.Duplicates = "keep"
	} else if intent.Duplicates == "" {
		intent.Duplicates = "skip"
	}
	keep := intent.Duplicates == "keep"
	var entries []music.Occurrence
	if in.Path == "playlist copy" {
		intent.Target = edit.Playlist
		intent.PlaylistID, intent.PlaylistName = dest.PlaylistID(), dest.Name
		if sources[0].ID == intent.PlaylistID {
			return review.Intent{}, &review.Impossible{Reason: "choose a destination different from the source"}
		}
		for _, v := range strings.Split(in.Value("positions"), ",") {
			n, _ := strconv.Atoi(v)
			intent.Positions = append(intent.Positions, n)
		}
		selected, err := edit.CopyEntries(sources[0], intent.Positions)
		if err != nil {
			return review.Intent{}, &review.Impossible{Reason: err.Error()}
		}
		entries = selected
	} else {
		for _, s := range sources {
			entries = append(entries, s.Entries...)
		}
	}
	for _, e := range entries {
		intent.Inputs = append(intent.Inputs, e.Resource)
	}
	intent.Plan = func(before music.Snapshot) (edit.PlanResult, error) {
		return edit.Copy(entries, faithful, func(tracks []music.Track) (edit.PlanResult, error) {
			if intent.Target == edit.NewPlaylist {
				return edit.Create(in.CreationSettings(in.Value("name")), tracks, keep)
			}
			at := len(before.Entries) + 1
			if in.Has("at") {
				at = in.Int("at")
			}
			return edit.Add(before, tracks, at, keep)
		})
	}
	return intent, nil
}
