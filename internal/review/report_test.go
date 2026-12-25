package review

import "testing"

func TestJ15ProgressPartition(t *testing.T) {
	p := Progress{Verified: []int{1}, Failed: []int{2}, Pending: []int{4}, Unverified: []int{3}}
	if !p.Valid(4) || !p.Attempted() {
		t.Fatal(p)
	}
	for _, group := range [][]int{nil, {2}, {0}, {5}, {3, 3}} {
		p.Unverified = group
		if p.Valid(4) {
			t.Fatal(p)
		}
	}
}

func TestJ04Delivery(t *testing.T) {
	for _, state := range []string{"pending", "recoverable", "unverified", "failed", "partial", "stopped", "stale", "expired"} {
		r := Proposal{State: state, Progress: &Progress{Verified: []int{1}}}
		if remove, inspect := r.Delivery(false); remove || inspect {
			t.Fatal(state)
		}
		remove, inspect := r.Delivery(true)
		keep := state == "recoverable" || state == "unverified"
		if inspect != keep || remove != (state != "pending" && !keep) {
			t.Fatal(state)
		}
	}
}
