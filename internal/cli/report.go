package cli

import (
	"fmt"
	"strings"

	"tidal-cli/internal/review"
)

func ProposalRows(rows []review.Summary) Result {
	r := Result{Kind: "proposal"}
	for _, p := range rows {
		r.Data = append(r.Data, Row{"id": p.ID, "state": p.State, "deadline": p.Deadline.UTC()})
	}
	return r
}

func numbers(v []int) []int {
	if v == nil {
		return []int{}
	}
	return v
}

func AddProgress(row Row, p *review.Progress) {
	row["verified"] = numbers(p.Verified)
	row["failed"] = numbers(p.Failed)
	row["pending"] = numbers(p.Pending)
	row["unverified"] = numbers(p.Unverified)
	if len(p.Differences) > 0 {
		row["differences"] = p.Differences
	}
	if p.Created != nil {
		row["created"] = p.Created
	}
}

func ShowResult(p review.Proposal) Result {
	r := PreviewResult(p)
	r.Status = "ok"
	if p.Progress != nil {
		AddProgress(r.Data[0], p.Progress)
	}
	return r
}

// ApplicationResult reports the cumulative outcome after a possible send.
// Before any attempt, failures go directly to stderr instead.
func ApplicationResult(p review.Proposal) Result {
	r := ProposalRows([]review.Summary{p.Summary()})
	g := p.Progress
	AddProgress(r.Data[0], g)
	state := p.State
	switch {
	case len(g.Unverified) > 0:
		r.Status = "unverified"
		state = "unverified"
	case p.State == "verified":
		r.Status = "verified"
		return r
	case len(g.Verified) > 0:
		r.Status = "partial"
	default:
		r.Status = "failed"
	}
	if state == "checking" {
		state = "stopped"
	}
	r.Data[0]["state"] = state
	reason := "Application stopped with state " + Quote(state) + "."
	if len(g.Failed) > 0 {
		reason = fmt.Sprintf("Change %d was refused or skipped.", g.Failed[0])
		reason += replacementFailure(p, g.Failed[0])
	}
	if len(g.Unverified) > 0 {
		reason = fmt.Sprintf("Change %d could not be verified.", g.Unverified[0])
	}
	if p.MissingCreationID() {
		reason += " No creation ID was saved. Check tidal playlist list --scope owned --all manually. Any follow-up requires a new preview and explicit approval."
	}
	exit := 7
	if r.Status == "unverified" {
		exit = 8
	}
	r.Diagnostic = &Failure{Exit: exit, Code: strings.ToUpper(r.Status), Message: reason + " Inspect with tidal proposal show " + Quote(p.ID) + "."}
	return r
}
