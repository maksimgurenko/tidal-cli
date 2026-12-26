package cli

import (
	"errors"
	"strconv"
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func (in Input) RemoveIntent(ref Ref) review.Intent {
	intent := edit.Remove{PlaylistID: ref.PlaylistID(), Entry: music.ItemID(in.Value("entry"))}
	if in.Has("positions") {
		for _, s := range strings.Split(in.Value("positions"), ",") {
			n, _ := strconv.Atoi(s)
			intent.Positions = append(intent.Positions, n)
		}
	}
	return review.Intent{Command: in.Path, Target: edit.Playlist, PlaylistID: intent.PlaylistID, PlaylistName: ref.Name, Positions: intent.Positions, Plan: func(s music.Snapshot) (edit.PlanResult, error) {
		return edit.Plan(intent, []music.Snapshot{s})
	}}
}

func PreviewError(err error, id string) error {
	var disagreement *library.Disagreement
	var impossible *review.Impossible
	var inspect *review.InspectionRequired
	switch {
	case errors.Is(err, review.ErrUnusable):
		return Fail(4, "UNUSABLE_PROPOSAL", "Use a full usable proposal ID from tidal proposal list.")
	case errors.Is(err, review.ErrRenamed):
		return Fail(5, "CONFLICT", "Playlist name changed during resolution. Preview again.")
	case errors.As(err, &disagreement):
		return Fail(5, "CONFLICT", disagreement.Error()+" Preview again.")
	case errors.As(err, &inspect):
		return Fail(4, "INSPECTION_REQUIRED", "Read tidal proposal show "+Quote(inspect.ID)+" first.")
	case errors.Is(err, review.ErrReadOnly):
		return Fail(3, "READ_ONLY", "Editing requires playlists.write and ownership. To preview a separate copy, use tidal playlist duplicate "+playlistArgument(id)+` --name "My copy".`)
	case errors.Is(err, review.ErrAccess):
		return Fail(3, "ACCESS", "Sign in with the required read and write permissions.")
	case errors.Is(err, review.ErrEvidence):
		return Fail(1, "INCOMPLETE", "Missing required review evidence.")
	case errors.Is(err, library.ErrNotFound), errors.Is(err, library.ErrIdentity):
		return Fail(4, "TARGET", "Missing target or ambiguous entry identity.")
	case errors.As(err, &impossible):
		return Fail(4, "IMPOSSIBLE", Quote(impossible.Reason))
	default:
		return err
	}
}

func mediaType(t string) string {
	switch t {
	case music.Tracks, music.Videos, music.Artists, music.Albums, music.Playlists:
		return strings.TrimSuffix(t, "s")
	}
	return t
}

func snapshotRow(s music.Snapshot, slots []edit.Slot) Row {
	entries := make([]Row, 0, len(s.Entries))
	tracks := 0
	for i, e := range s.Entries {
		if e.Resource.Type == music.Tracks {
			tracks++
		}
		var addition any
		if e.ItemID == "" {
			addition = slots[i].Addition
		}
		entries = append(entries, Row{"position": e.Position, "type": mediaType(e.Resource.Type), "id": e.Resource.ID, "entryId": known(e.ItemID), "addition": addition})
	}
	d, partial := s.Duration()
	return Row{"id": known(s.ID), "name": known(s.Name), "description": s.Description, "visibility": known(s.Visibility), "entryCount": len(entries), "trackCount": tracks, "duration": d.Seconds(), "partialDuration": partial, "entries": entries}
}

func changeRow(c edit.Change, batch bool) Row {
	row := Row{"op": c.Op}
	if batch {
		row["request"] = c.Request
	}
	if c.Ref.ID != "" {
		row["ref"] = mediaType(c.Ref.Type) + ":" + c.Ref.ID
	}
	if c.EntryID != "" {
		row["entryId"] = c.EntryID
	}
	if c.Op == edit.OpMove || c.Op == edit.OpAdd {
		row["beforeEntryId"] = known(c.BeforeEntryID)
	}
	if c.Settings.Name != nil {
		row["name"] = *c.Settings.Name
	}
	if c.Settings.Description != nil {
		row["description"] = *c.Settings.Description
	}
	if c.Settings.Visibility != nil {
		row["visibility"] = *c.Settings.Visibility
	}
	return row
}

// PreviewResult is also the base for proposal show. Progress is separate
// from the immutable reviewed order, snapshots and supplied report.
func PreviewResult(proposal review.Proposal) Result {
	p := proposal.Plan
	changes := make([]Row, len(p.Changes))
	for i, c := range p.Changes {
		changes[i] = changeRow(c, len(p.Changes) > len(p.Requests))
	}
	skipped := make([]Row, len(p.Skips))
	for i, s := range p.Skips {
		skipped[i] = Row{"input": s.Input, "reason": s.Reason}
	}
	row := Row{"id": known(proposal.ID), "state": known(proposal.State), "deadline": nil, "accountId": proposal.AccountID, "target": p.Target, "changes": changes, "skipped": skipped}
	if p.Target != edit.Collection {
		row["before"], row["after"] = nil, nil
		if p.Target == edit.Playlist {
			row["target"] = p.Before.ID
			row["before"] = snapshotRow(p.Before, nil)
		}
		if p.After.ID != "" || p.Target == edit.NewPlaylist {
			var slots []edit.Slot
			if len(p.Requests) > 0 {
				slots = p.Requests[len(p.Requests)-1].Slots
			}
			row["after"] = snapshotRow(p.After, slots)
		}
	}
	out := Result{Kind: "proposal", Status: "unchanged", Data: []Row{row}, preview: &proposal}
	if proposal.ID != "" {
		out.Status = "preview"
		row["deadline"] = proposal.Deadline
	}
	if len(proposal.Report) > 0 {
		out.Report = proposal.Report
	}
	return out
}
