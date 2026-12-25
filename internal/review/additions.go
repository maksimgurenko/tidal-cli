package review

import (
	"fmt"
	"slices"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

// Compare the retained sequence on both sides of the insertion independently
// of any omissions. The interval between those sides is the only place a
// fresh occurrence can count.
func (p Proposal) additions(r edit.Request, want, got music.Snapshot, reply Response) error {
	changes := p.Plan.Changes[r.First-1 : r.Last]
	start := slices.Index(r.Slots, edit.Slot{Addition: r.First})
	count := len(got.Entries) - len(want.Entries) + len(changes)
	if start < 0 || count < 0 || count > len(changes) {
		return p.drift("entryCount", len(want.Entries), len(got.Entries))
	}
	if count != len(changes) {
		p.drift("entryCount", len(want.Entries), len(got.Entries))
	}
	fresh := got.Entries[start : start+count]
	seen := map[music.ItemID]bool{}
	for _, x := range p.Plan.Before.Entries {
		seen[x.ItemID] = true
	}
	for n, id := range p.Progress.Bindings {
		if n < r.First {
			seen[id] = true
		}
	}
	for i, x := range fresh {
		if x.ItemID == "" || seen[x.ItemID] {
			return p.drift(fmt.Sprintf("entries[%d].entryId", start+i+1), "fresh distinct ID", x.ItemID)
		}
		seen[x.ItemID] = true
	}
	want.Entries = slices.Replace(want.Entries, start, start+len(changes), fresh...)
	if err := p.comparePlaylist(want, got); err != nil {
		return err
	}
	if reply.Added != nil {
		if len(reply.Added) != count {
			return p.drift("addedCount", len(reply.Added), count)
		}
		for i, x := range reply.Added {
			if x.Ref != fresh[i].Resource {
				return p.drift(fmt.Sprintf("added[%d].resource", i+1), x.Ref, fresh[i].Resource)
			}
			if x.ItemID != "" && x.ItemID != fresh[i].ItemID {
				return p.drift(fmt.Sprintf("added[%d].entryId", i+1), x.ItemID, fresh[i].ItemID)
			}
		}
	}
	return p.attribute(changes, fresh, reply.Skipped)
}

// The earliest and latest order-preserving matches bound every possible
// alignment. A slot is proven only when both agree on the same occurrence.
func (p Proposal) attribute(changes []edit.Change, fresh []music.Occurrence, skips []Skipped) error {
	g := p.Progress
	missing := map[music.ResourceKey]int{}
	for _, c := range changes {
		missing[c.Ref]++
	}
	for _, x := range fresh {
		missing[x.Resource]--
	}
	omitted := map[music.ResourceKey]int{}
	for _, s := range skips {
		switch s.Reason {
		case "NOT_FOUND":
		case "ALREADY_PRESENT":
			before := p.Plan.Before
			if changes[0].Request > 1 {
				before = p.Plan.Requests[changes[0].Request-2].After
			}
			present := slices.ContainsFunc(before.Entries, func(x music.Occurrence) bool { return x.Resource == s.Ref })
			if !present {
				return p.drift("alreadyPresent."+s.Ref.ID, true, false)
			}
		default:
			return ErrEvidence
		}
		omitted[s.Ref]++
		if omitted[s.Ref] > missing[s.Ref] {
			return p.drift("skipped."+s.Ref.ID, omitted[s.Ref], missing[s.Ref])
		}
	}
	if len(changes) == len(fresh) {
		for i, x := range fresh {
			if changes[i].Ref != x.Resource {
				return p.drift(fmt.Sprintf("added[%d].resource", i+1), changes[i].Ref, x.Resource)
			}
		}
	}
	earliest := make([]int, len(fresh))
	j := 0
	for i, x := range fresh {
		for j < len(changes) && changes[j].Ref != x.Resource {
			j++
		}
		if j == len(changes) {
			return p.drift(fmt.Sprintf("added[%d].resource", i+1), changes[i].Ref, x.Resource)
		}
		earliest[i] = j
		j++
	}
	ids := map[int]music.ItemID{}
	possible := map[int]bool{}
	j = len(changes) - 1
	for i := len(fresh) - 1; i >= 0; i-- {
		for changes[j].Ref != fresh[i].Resource {
			j--
		}
		for k := earliest[i]; k <= j; k++ {
			if changes[k].Ref == fresh[i].Resource {
				possible[changes[k].Number] = true
			}
		}
		if earliest[i] == j {
			ids[changes[j].Number] = fresh[i].ItemID
		}
		j--
	}
	for _, c := range changes {
		if prior := g.Bindings[c.Number]; prior != "" && ids[c.Number] != prior {
			return p.drift(fmt.Sprintf("addition[%d].entryId", c.Number), prior, ids[c.Number])
		}
		if slices.Contains(g.Failed, c.Number) && possible[c.Number] {
			return ErrEvidence
		}
	}
	var unknown []int
	for _, n := range g.Unverified {
		ref := p.Plan.Changes[n-1].Ref
		switch {
		case ids[n] != "":
			if g.Bindings == nil {
				g.Bindings = map[int]music.ItemID{}
			}
			g.Bindings[n] = ids[n]
			g.Verified = append(g.Verified, n)
		case !possible[n] && omitted[ref] == missing[ref] && omitted[ref] > 0:
			g.Failed = append(g.Failed, n)
		default:
			unknown = append(unknown, n)
		}
	}
	g.Unverified = unknown
	if len(unknown) > 0 {
		return ErrUnverified
	}
	return nil
}
