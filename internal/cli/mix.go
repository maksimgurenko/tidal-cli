package cli

import "tidal-cli/internal/library"

func mixRow(r library.Resource) Row {
	return Row{"id": r.Key.ID, "mixType": r.MixType, "name": known(r.Name)}
}
