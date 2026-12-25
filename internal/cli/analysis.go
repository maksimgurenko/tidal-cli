package cli

import (
	"context"
	"errors"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

// Analysis carries playlist access and diagnostics until the profile closes.
type Analysis struct {
	Open       func(context.Context, string) (library.Playlist, error)
	App        library.Reader
	ReadError  func(error) error
	Issues     []Issue
	Diagnostic *Failure
	Note       string
}

func (a *Analysis) incomplete(source, reason string, err error) {
	a.Issues = append(a.Issues, Issue{Input: source, Reason: reason})
	var f *Failure
	if errors.As(a.ReadError(err), &f) && f.Code == "RATE_LIMIT" {
		a.Diagnostic = f
	}
}

// Snapshot records a failed traversal alongside its usable prefix. Stop
// requesting further sources when Diagnostic indicates a rate limit.
func (a *Analysis) Snapshot(ctx context.Context, raw string) (music.Snapshot, error) {
	list, err := a.Open(ctx, raw)
	if errors.Is(err, library.ErrNotFound) {
		return music.Snapshot{}, Fail(4, "NOT_FOUND", "Playlist not found.")
	}
	if err != nil {
		return music.Snapshot{}, a.ReadError(err)
	}
	s, err := list.InspectSnapshot(ctx)
	if err != nil {
		if s.ID == "" || errors.Is(err, context.Canceled) {
			return music.Snapshot{}, a.ReadError(err)
		}
		a.incomplete("playlist:"+string(s.ID), "Playlist traversal stopped early.", err)
	}
	return s, nil
}
