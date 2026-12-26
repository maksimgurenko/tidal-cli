package review

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

type LiveEvidence interface {
	Evidence
	Eligibility(context.Context, music.ResourceKey) (music.Track, error)
}

type Observation struct {
	AccountID music.AccountID
	Country   string
	Grants    []string
	Evidence  LiveEvidence
	Writer    Writer
}

func (p Proposal) drift(field string, expected, observed any) error {
	p.Progress.Differences = append(p.Progress.Differences, Difference{field, expected, observed})
	return ErrStale
}

func (a Approval) check(ctx context.Context, p Proposal) (Writer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	live, err := a.Live(ctx)
	if err == nil {
		err = p.compare(ctx, live)
	}
	var mismatch interface{ Difference() (string, any, any) }
	if errors.As(err, &mismatch) {
		field, want, got := mismatch.Difference()
		return nil, p.drift(field, want, got)
	}
	return live.Writer, err
}

func (p Proposal) checkAccess(live Observation) error {
	if live.AccountID == "" || live.Country == "" {
		return ErrEvidence
	}
	if p.AccountID != live.AccountID {
		return p.drift("accountId", p.AccountID, live.AccountID)
	}
	if p.Country != live.Country {
		return p.drift("country", p.Country, live.Country)
	}
	if live.Grants == nil {
		return ErrEvidence
	}
	for _, g := range RequiredGrants(p.Plan.Target) {
		if !slices.Contains(live.Grants, g) {
			return p.drift("grants", p.Grants, live.Grants)
		}
	}
	if live.Evidence == nil {
		return ErrEvidence
	}
	return nil
}

func (p Proposal) compare(ctx context.Context, live Observation) error {
	if err := p.checkAccess(live); err != nil {
		return err
	}
	done := len(p.Progress.Verified)
	switch p.Plan.Target {
	case edit.Collection:
		return p.membership(ctx, live.Evidence, done)
	case edit.NewPlaylist, edit.Playlist:
		if p.Plan.Target == edit.Playlist || done > 0 {
			want, err := p.expectedAfter(done)
			if err != nil {
				return err
			}
			got, err := live.Evidence.Playlist(ctx, want.ID)
			if err != nil {
				return err
			}
			if err := p.comparePlaylist(want, got); err != nil {
				return err
			}
			switch p.Command {
			case "playlist sort", "playlist shuffle", "playlist refresh", "playlist rotate":
				expected, observed := edit.TrackPositions(want), edit.TrackPositions(got)
				if !slices.Equal(expected, observed) {
					return p.drift("eligibleTrackPositions", expected, observed)
				}
			}
		}
	default:
		return ErrEvidence
	}
	checked := map[music.ResourceKey]bool{}
	for _, c := range p.Plan.Changes[done:] {
		if c.Op != edit.OpAdd || checked[c.Ref] {
			continue
		}
		t, err := live.Evidence.Eligibility(ctx, c.Ref)
		if err != nil {
			return err
		}
		if t.ResourceKey() != c.Ref || t.Region != p.Country {
			return ErrEvidence
		}
		switch t.Availability {
		case music.Available:
			checked[c.Ref] = true
		case music.Unavailable:
			return p.drift("streamable."+c.Ref.ID, true, false)
		default:
			return ErrEvidence
		}
	}
	return nil
}

func (p Proposal) membership(ctx context.Context, e Evidence, done int) error {
	groups := map[string][]music.ResourceKey{}
	for _, c := range p.Plan.Changes {
		refs, ok := groups[c.Ref.Type]
		if !ok {
			var err error
			refs, err = e.Favorites(ctx, strings.TrimSuffix(c.Ref.Type, "s"))
			if err != nil {
				return err
			}
			groups[c.Ref.Type] = refs
		}
		want := (c.Op == edit.OpSave) == (c.Number <= done)
		if got := slices.Contains(refs, c.Ref); got != want {
			return p.drift("membership."+c.Ref.Type+"."+c.Ref.ID, want, got)
		}
	}
	return nil
}

func (p Proposal) expectedAfter(n int) (music.Snapshot, error) {
	if n == 0 {
		return p.Plan.Before, nil
	}
	prior := p.Plan.Requests[p.Plan.Changes[n-1].Request-1]
	s := prior.After
	s.Revision = p.Progress.VerifiedRevision
	if p.Plan.Target == edit.NewPlaylist {
		if p.Progress.Created == nil || p.Progress.Created.ID == "" {
			return s, ErrEvidence
		}
		s.ID = music.PlaylistID(p.Progress.Created.ID)
		s.OwnerID = p.AccountID
	}
	s.Entries = slices.Clone(s.Entries)
	for i, slot := range prior.Slots {
		s.Entries[i].PlaylistID = s.ID
		if slot.Addition != 0 {
			id := p.Progress.Bindings[slot.Addition]
			if id == "" {
				return s, ErrEvidence
			}
			s.Entries[i].ItemID = id
		}
	}
	return s, nil
}

func (p Proposal) comparePlaylist(want, got music.Snapshot) error {
	if got.ID == "" || got.OwnerID == "" || got.Name == "" || got.Visibility == "" {
		return ErrEvidence
	}
	for _, d := range []Difference{
		{"id", want.ID, got.ID}, {"ownerId", p.AccountID, got.OwnerID}, {"name", want.Name, got.Name},
		{"description", want.Description, got.Description}, {"visibility", want.Visibility, got.Visibility},
		{"entryCount", len(want.Entries), len(got.Entries)},
	} {
		if !reflect.DeepEqual(d.Expected, d.Observed) {
			return p.drift(d.Field, d.Expected, d.Observed)
		}
	}
	for i, x := range want.Entries {
		y := got.Entries[i]
		if y.ItemID == "" || y.Resource.ID == "" || y.Resource.Type == "" {
			return ErrEvidence
		}
		if x.Resource != y.Resource {
			return p.drift(fmt.Sprintf("entries[%d].resource", i+1), x.Resource, y.Resource)
		}
		if x.ItemID != y.ItemID {
			return p.drift(fmt.Sprintf("entries[%d].entryId", i+1), x.ItemID, y.ItemID)
		}
	}
	if want.Revision != "" && got.Revision != want.Revision {
		if got.Revision == "" {
			return ErrEvidence
		}
		return p.drift("revision", want.Revision, got.Revision)
	}
	if want.PlaylistType != "" && got.PlaylistType != want.PlaylistType {
		if got.PlaylistType == "" {
			return ErrEvidence
		}
		return p.drift("playlistType", want.PlaylistType, got.PlaylistType)
	}
	return nil
}
