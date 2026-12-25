package edit

import (
	"testing"

	"tidal-cli/internal/music"
)

func TestF03F04PlanFavorites(t *testing.T) {
	for _, op := range []Op{OpSave, OpUnsave} {
		change := op == OpUnsave
		track := Favorite{music.ResourceKey{Type: music.Tracks, ID: "101"}, "Run", change}
		album := Favorite{music.ResourceKey{Type: music.Albums, ID: "101"}, "Album", change}
		skip := Favorite{music.ResourceKey{Type: music.Tracks, ID: "102"}, "Live", !change}
		p, err := PlanFavorites(op, []Favorite{skip, track, track, album, skip})
		if err != nil || p.Validate() != nil || len(p.Changes) != 2 || len(p.Requests) != 2 || len(p.Skips) != 3 {
			t.Fatal(p, err)
		}
		for i, want := range []Favorite{track, album} {
			c := p.Changes[i]
			if c.Ref != want.Ref || c.Label != want.Label || c.Op != op || c.Number != i+1 || c.Request != i+1 {
				t.Fatal(c)
			}
		}
		reason := "already saved"
		if op == OpUnsave {
			reason = "already absent"
		}
		if p.Skips[0].Input != 1 || p.Skips[0].Reason != reason || p.Skips[1].Input != 3 || p.Skips[1].Reason != "repeated input" || p.Skips[2].Input != 5 || p.Skips[2].Reason != "repeated input" {
			t.Fatal(p.Skips)
		}
	}
}
