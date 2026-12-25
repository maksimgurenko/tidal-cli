package store

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/review"
)

func TestJ04J15Retention(t *testing.T) {
	for _, tc := range []struct {
		marker, state   string
		progress        review.Progress
		barrier, retain bool
	}{
		{"checking", "stopped", review.Progress{Pending: []int{1, 2}}, false, false},
		{"checking", "stopped", review.Progress{Verified: []int{1}, Pending: []int{2}}, true, false},
		{"in-flight", "unverified", review.Progress{Unverified: []int{1}, Pending: []int{2}}, true, true},
		{"recoverable", "recoverable", review.Progress{Verified: []int{1}, Pending: []int{2}}, true, true},
		{"partial", "partial", review.Progress{Verified: []int{1}, Failed: []int{2}}, true, false},
		{"failed", "failed", review.Progress{Failed: []int{1}, Pending: []int{2}}, true, false},
		{"verified", "verified", review.Progress{Verified: []int{1, 2}}, false, false},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			isolate(t)
			ctx := t.Context()
			scope := review.Scope{ClientID: "demo", AccountID: "u1"}
			now := time.Unix(3600, 0).UTC()
			data, err := json.Marshal(review.Payload{Scope: scope, Version: 1, Nonce: "1", Expires: now, Plan: edit.PlanResult{Changes: []edit.Change{{Number: 1}, {Number: 2}}}})
			if err != nil {
				t.Fatal(err)
			}
			id := review.Digest(data)
			t.Run("seed", func(t *testing.T) {
				p := openProfile(t)
				if err := p.SaveAppSettings(ctx, "demo", "US", ""); err != nil {
					t.Fatal(err)
				}
				if err := p.SaveSession(ctx, "u1", "MX", []string{"user.read"}); err != nil {
					t.Fatal(err)
				}
				if err := p.InsertProposal(ctx, scope, id, data); err != nil {
					t.Fatal(err)
				}
				raw, err := json.Marshal(tc.progress)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := p.db.Exec("UPDATE proposals SET state=?,progress=?", tc.marker, string(raw)); err != nil {
					t.Fatal(err)
				}
			})
			p := openProfile(t)
			if tc.marker == "recoverable" {
				now = now.Add(-time.Second)
			}
			rows, err := review.List(ctx, p, scope, now)
			if err != nil || len(rows) != 1 || rows[0].State != tc.state {
				t.Fatal(rows, err)
			}
			if err := p.CheckReports(ctx, scope); (err != nil) != tc.barrier {
				t.Fatal(err)
			}
			if _, err := review.Reject(ctx, p, scope, id, now); !errors.Is(err, review.ErrUnusable) {
				t.Fatal(err)
			}
			r, err := review.Inspect(ctx, p, scope, id, now)
			if err != nil || !r.Progress.Valid(2) {
				t.Fatal(err)
			}
			if err = p.Delivered(ctx, r, false); err != nil {
				t.Fatal(err)
			}
			if tc.barrier {
				if err = p.CheckReports(ctx, scope); err == nil {
					t.Fatal("cleared by ordinary result")
				}
				if err = p.Delivered(ctx, r, true); err != nil {
					t.Fatal(err)
				}
			}
			if err = p.CheckReports(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if _, err = p.Load(ctx, scope, id); (err == nil) != tc.retain {
				t.Fatal(err)
			}
			if tc.marker == "recoverable" {
				r, err = review.Inspect(ctx, p, scope, id, r.Deadline)
				if err != nil || r.State != "expired" || len(r.Progress.Verified) != 1 {
					t.Fatal(err, r)
				}
			}
		})
	}
}

func TestK04PurgeScope(t *testing.T) {
	isolate(t)
	p := openProfile(t)
	ctx := t.Context()
	if err := p.SaveAppSettings(ctx, "demo", "US", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveSession(ctx, "u1", "MX", []string{"user.read"}); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveRules(ctx, "u1", "gym", []string{"--from", "favorites"}); err != nil {
		t.Fatal(err)
	}
	s := review.Scope{ClientID: "demo", AccountID: "u1"}
	now := time.Unix(3600, 0).UTC()
	for _, scope := range []review.Scope{s, {ClientID: "other", AccountID: "u1"}, {ClientID: "demo", AccountID: "u2"}} {
		data, err := json.Marshal(review.Payload{Scope: scope, Version: 1, Nonce: "1", Expires: now, Plan: edit.PlanResult{Changes: []edit.Change{{Number: 1}}}})
		if err != nil {
			t.Fatal(err)
		}
		id := review.Digest(data)
		if err = p.InsertProposal(ctx, scope, id, data); err != nil {
			t.Fatal(err)
		}
		if _, err = review.Reject(ctx, p, s, id, now); !errors.Is(err, review.ErrUnusable) {
			t.Fatal(err)
		}
	}
	rows, err := review.List(ctx, p, s, now)
	if err != nil || len(rows) != 1 || rows[0].State != "expired" {
		t.Fatal(rows, err)
	}
	if _, err = p.db.Exec("CREATE TRIGGER block BEFORE DELETE ON personal_session BEGIN SELECT RAISE(ABORT,'fail'); END"); err != nil {
		t.Fatal(err)
	}
	if p.Purge(ctx, "demo", "u1") == nil {
		t.Fatal("accepted failed purge")
	}
	if _, err = p.Load(ctx, s, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = p.db.Exec("DROP TRIGGER block"); err != nil {
		t.Fatal(err)
	}
	if err = p.Purge(ctx, "demo", "u1"); err != nil {
		t.Fatal(err)
	}
	if err = p.FinishLogout(ctx, "demo", "u1"); err != nil {
		t.Fatal(err)
	}
	if err = p.SaveSession(ctx, "u1", "MX", []string{"user.read"}); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Load(ctx, s, rows[0].ID); !errors.Is(err, review.ErrUnusable) {
		t.Fatal(err)
	}
	var n int
	if err = p.db.QueryRow("SELECT count(*) FROM proposals").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if args, err := p.LoadRules(ctx, "u1", "gym"); err != nil || len(args) != 2 {
		t.Fatal(args, err)
	}
}
