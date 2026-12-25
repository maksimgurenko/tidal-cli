package review

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
)

// Request contains exactly the non-secret replay identity, never headers or credentials.
type Request struct {
	Method, Path, Query, Body, Key string
}

type Attempt struct {
	Request
	At      time.Time
	Changes []int
	Unsent  bool
	Status  int
}

type Writer interface {
	Prepare(music.PlaylistID, []edit.Change) (Prepared, error)
}

type Prepared interface {
	Request() Request
	Send(context.Context, AuthorizedStep) (status int, err error)
}

// Only dispatch can mint this single-use capability, after RecordStep commits.
// Copies share the same guard. The adapter consumes it at the transport boundary.
type AuthorizedStep struct {
	request Request
	used    *atomic.Bool
	check   func() error
}

func (s AuthorizedStep) Consume(req Request) error {
	if s.used == nil || s.request != req || !s.used.CompareAndSwap(false, true) {
		return ErrUnusable
	}
	return s.check()
}

var ErrUnverified = errors.New("request outcome unverified")

func (a Approval) dispatch(ctx context.Context, p Proposal, w Writer) (Proposal, error) {
	first := len(p.Progress.Verified)
	batch := p.Plan.Requests[p.Plan.Changes[first].Request-1]
	prepared, err := w.Prepare(p.Plan.Before.ID, p.Plan.Changes[first:batch.Last])
	if err != nil {
		if e := a.Store.CloseCheck(context.WithoutCancel(ctx), p, "stopped"); e != nil {
			return p, e
		}
		p.State = "stopped"
		p.Revision++
		return p, err
	}
	req := prepared.Request()
	g := *p.Progress
	n := batch.Last - first
	g.Unverified = slices.Clone(g.Pending[:n])
	g.Pending = g.Pending[n:]
	g.Attempts = append(slices.Clone(g.Attempts), Attempt{Request: req, Changes: g.Unverified, At: a.Now().UTC()})
	checking := p
	p.Progress = &g
	if err := a.Store.RecordStep(ctx, p, "in-flight"); err != nil {
		return checking, err
	}
	p.State = "in-flight"
	p.Revision++

	var started bool
	step := AuthorizedStep{request: req, used: new(atomic.Bool), check: func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !a.Now().Before(p.Deadline) {
			return ErrUnusable
		}
		started = true
		return nil
	}}
	status, err := prepared.Send(ctx, step)
	// Invalidate even an unused capability when the adapter returns.
	step.used.Store(true)
	last := &g.Attempts[len(g.Attempts)-1]
	if !started {
		unsent := *checking.Progress
		unsent.Attempts = slices.Clone(g.Attempts)
		unsent.Attempts[len(g.Attempts)-1].Unsent = true
		closed := p
		closed.Progress = &unsent
		state := "stopped"
		if !a.Now().Before(p.Deadline) {
			state = "expired"
		}
		if e := a.Store.RecordStep(context.WithoutCancel(ctx), closed, state); e != nil {
			return p, ErrUnverified
		}
		closed.State = state
		closed.Revision++
		if err == nil {
			err = ErrUnusable
		}
		return closed, err
	}
	if status != 0 {
		last.Status = status
		if e := a.Store.RecordStep(context.WithoutCancel(ctx), p, "in-flight"); e != nil {
			return p, ErrUnverified
		}
		p.Revision++
	}
	// Readback owns the final disposition. A response alone is never success.
	return p, ErrUnverified
}
