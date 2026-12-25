package edit

import (
	"fmt"

	"tidal-cli/internal/music"
)

// Favorite describes one exact input at preview time, including repeats.
type Favorite struct {
	Ref   music.ResourceKey
	Label string
	Saved bool
}

func PlanFavorites(op Op, inputs []Favorite) (PlanResult, error) {
	if op != OpSave && op != OpUnsave {
		return PlanResult{}, fmt.Errorf("invalid collection operation")
	}
	d := Draft{Target: Collection}
	seen := map[music.ResourceKey]bool{}
	for i, item := range inputs {
		reason := ""
		switch {
		case seen[item.Ref]:
			reason = "repeated input"
		case item.Saved && op == OpSave:
			reason = "already saved"
		case !item.Saved && op == OpUnsave:
			reason = "already absent"
		default:
			d.Operations = append(d.Operations, Operation{Op: op, Ref: item.Ref, Label: item.Label})
		}
		if reason != "" {
			d.Skips = append(d.Skips, Skip{Input: i + 1, Reason: reason})
		}
		seen[item.Ref] = true
	}
	return Compile(d)
}
