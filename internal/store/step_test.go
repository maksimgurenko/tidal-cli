package store

import (
	"testing"
	"tidal-cli/internal/review"
)

func TestRecordStepRollback(t *testing.T) {
	isolate(t)
	p := openProfile(t)
	ctx := t.Context()
	id := seedClaim(t, p)
	r, err := review.Approve(ctx, acceptance(p), id)
	if err != nil {
		t.Fatal(err)
	}
	r.Progress.Unverified = []int{1}
	r.Progress.Pending = []int{2}
	r.Progress.Attempts = []review.Attempt{{Request: review.Request{Method: "POST", Path: "/fixture", Key: "a"}, Changes: []int{1}, At: claimTime}}
	if _, err = p.db.Exec(`CREATE TRIGGER fault BEFORE UPDATE ON proposals WHEN NEW.state='in-flight' BEGIN SELECT RAISE(ABORT,'fault'); END`); err != nil {
		t.Fatal(err)
	}
	if p.RecordStep(ctx, r, "in-flight") == nil {
		t.Fatal("missing commit failure")
	}
	got, err := p.Load(ctx, claimScope, id)
	if err != nil || got.State != "checking" || len(got.Progress.Attempts) != 0 || len(got.Progress.Pending) != 2 {
		t.Fatal(err, got.State)
	}
}
