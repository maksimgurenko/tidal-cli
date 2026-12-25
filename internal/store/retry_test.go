package store

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

// Kill the actual lock holder on either side of SQLite commits. No close,
// cleanup or in-memory state survives into the recovering process.
type crashStore struct {
	*Profile
	marker string
}

func (s crashStore) stop(marker string) {
	if marker == s.marker {
		if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
			panic(err)
		}
	}
}

func (s crashStore) Claim(ctx context.Context, p review.Proposal, now time.Time) error {
	s.stop("before-claim")
	if err := s.Profile.Claim(ctx, p, now); err != nil {
		return err
	}
	s.stop("checking-" + p.State)
	return nil
}

func (s crashStore) RecordStep(ctx context.Context, p review.Proposal, state string) error {
	if err := s.Profile.RecordStep(ctx, p, state); err != nil {
		return err
	}
	if p.State == "checking" {
		s.stop("before-send")
	} else {
		s.stop("response")
	}
	return nil
}

func (s crashStore) Checkpoint(ctx context.Context, p review.Proposal, state string) error {
	s.stop("before-" + state)
	if err := s.Profile.Checkpoint(ctx, p, state); err != nil {
		return err
	}
	s.stop(state)
	return nil
}

func TestJ08J18Crash(t *testing.T) {
	if marker := os.Getenv("TEST_CRASH_MARKER"); marker != "" {
		db := openProfile(t)
		s := crashStore{db, marker}
		w := &scriptedWrite{}
		w.send = func(n int) review.Response {
			w.refs = append(w.refs, music.ResourceKey{Type: music.Tracks, ID: []string{"a", "b"}[n-1]})
			s.stop("lost-reply")
			return review.Response{Status: 200}
		}
		a := scriptedApproval(db, w, edit.Collection)
		a.Store = s
		_, err := review.Approve(t.Context(), a, os.Getenv("TEST_PROPOSAL"))
		t.Fatal("missed marker", marker, err)
	}
	for _, tc := range []struct {
		marker, state, outcome string
		attempts, status       int
		expired                bool
	}{
		{"before-claim", "pending", "", 0, 0, false},
		{"checking-pending", "stopped", "", 0, 0, false},
		{"before-send", "unverified", "unverified", 1, 0, false},
		{"lost-reply", "unverified", "partial", 1, 0, true},
		{"response", "unverified", "partial", 1, 200, false},
		{"before-recoverable", "unverified", "partial", 1, 200, false},
		{"recoverable", "recoverable", "verified", 1, 200, false},
		{"recoverable", "recoverable", "expired", 1, 200, true},
		{"checking-recoverable", "stopped", "", 1, 200, false},
		{"before-verified", "unverified", "verified", 2, 200, true},
		{"verified", "verified", "", 2, 200, true},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			isolate(t)
			ctx := t.Context()
			var id string
			t.Run("preview", func(t *testing.T) { id = seedClaim(t, openProfile(t)) })
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestJ08J18Crash$")
			cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "XDG_STATE_HOME=" + os.Getenv("XDG_STATE_HOME"), "TEST_CRASH_MARKER=" + tc.marker, "TEST_PROPOSAL=" + id}
			if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != -1 {
				t.Fatal(err, string(out))
			}
			db := openProfile(t)
			p, err := review.Inspect(ctx, db, claimScope, id, claimTime)
			if err != nil || p.State != tc.state {
				t.Fatal(err, p.State)
			}
			if tc.attempts > 0 {
				if len(p.Progress.Attempts) != tc.attempts || p.Progress.Attempts[tc.attempts-1].Status != tc.status {
					t.Fatal(p.Progress)
				}
			}
			w := &scriptedWrite{}
			if tc.attempts > 0 && tc.marker != "before-send" {
				w.refs = []music.ResourceKey{p.Plan.Changes[0].Ref}
			}
			if tc.attempts == 2 {
				w.refs = append(w.refs, p.Plan.Changes[1].Ref)
			}
			w.send = func(n int) review.Response {
				if tc.state != "recoverable" || tc.expired || n != 1 {
					t.Fatal("replayed")
				}
				w.refs = append(w.refs, p.Plan.Changes[1].Ref)
				return review.Response{Status: 200}
			}
			a := scriptedApproval(db, w, edit.Collection)
			if tc.expired {
				a.Now = func() time.Time { return p.Deadline }
			}
			var required *review.InspectionRequired
			if tc.attempts > 0 && p.State != "verified" {
				if _, err := review.Retry(ctx, a, id); !errors.As(err, &required) {
					t.Fatal(err)
				}
				if err := db.Delivered(ctx, p, true); err != nil {
					t.Fatal(err)
				}
			}
			got, err := review.Retry(ctx, a, id)
			if tc.outcome == "" {
				if !errors.Is(err, review.ErrUnusable) {
					t.Fatal(err)
				}
				return
			}
			if got.State != tc.outcome || !got.Deadline.Equal(p.Deadline) || !got.Progress.Valid(2) || (err == nil) != (got.State == "verified") {
				t.Fatal(err, got.State, got.Progress)
			}
			if tc.state == "recoverable" && !tc.expired {
				if w.sends != 1 || len(got.Progress.Attempts) != 2 || !slices.Equal(got.Progress.Attempts[1].Changes, []int{2}) {
					t.Fatal(got.Progress)
				}
			} else if w.sends != 0 {
				t.Fatal(w.sends)
			}
			if got.State != "verified" && !errors.As(db.CheckReports(ctx, claimScope), &required) {
				t.Fatal("missing new inspection barrier")
			}
			if got.State == "partial" && (!slices.Equal(got.Progress.Verified, []int{1}) || !slices.Equal(got.Progress.Pending, []int{2})) {
				t.Fatal(got.Progress)
			}
		})
	}
}
