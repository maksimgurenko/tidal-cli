package cli

import "tidal-cli/internal/review"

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
