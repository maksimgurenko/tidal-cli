package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/review"
)

func TestJ07ApplicationResult(t *testing.T) {
	for _, tc := range []struct {
		state, status string
		exit          int
		g             review.Progress
	}{
		{"verified", "verified", 0, review.Progress{Verified: []int{1, 2, 3}}},
		{"partial", "partial", 7, review.Progress{Verified: []int{1}, Failed: []int{2}, Pending: []int{3}}},
		{"expired", "partial", 7, review.Progress{Verified: []int{1}, Pending: []int{2, 3}}},
		{"failed", "failed", 7, review.Progress{Failed: []int{1}, Pending: []int{2, 3}}},
		{"in-flight", "unverified", 8, review.Progress{Verified: []int{1}, Unverified: []int{2}, Pending: []int{3}, Differences: []review.Difference{{Field: "membership", Expected: true, Observed: false}}}},
	} {
		var b, diag bytes.Buffer
		p := review.Proposal{ID: "fixture", State: tc.state, Progress: &tc.g}
		in := Input{Streams: Streams{Out: &b}, Options: map[string][]string{"json": {"true"}}}
		code := Status(&diag, in.Deliver(ApplicationResult(p)))
		var result struct {
			Status string
			Data   []review.Progress
		}
		if code != tc.exit || json.Unmarshal(b.Bytes(), &result) != nil || result.Status != tc.status || !result.Data[0].Valid(3) || strings.Contains(b.String(), "null") || (code != 0) != strings.Contains(diag.String(), "proposal show") {
			t.Fatal(code, b.String(), diag.String())
		}
		if code == 8 && !strings.Contains(b.String(), `"expected":true,"observed":false`) {
			t.Fatal(b.String())
		}
	}
}

func TestJ15ManualInspection(t *testing.T) {
	p := review.Proposal{State: "unverified", Progress: &review.Progress{Unverified: []int{1}, Pending: []int{2}, Attempts: []review.Attempt{{Changes: []int{1}}}}}
	p.Plan.Changes = []edit.Change{{Operation: edit.Operation{Op: edit.OpCreate}}, {Operation: edit.Operation{Op: edit.OpAdd}}}
	r := ApplicationResult(p)
	if r.Diagnostic.Exit != 8 || !strings.Contains(r.Diagnostic.Message, "tidal playlist list --scope owned --all") {
		t.Fatal(r)
	}
}
