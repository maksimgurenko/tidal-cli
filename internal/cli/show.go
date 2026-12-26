package cli

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

func (r Ref) ResourceKey() music.ResourceKey {
	return music.ResourceKey{Type: r.Kind + "s", ID: r.ID}
}

var simpleID = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

func playlistArgument(id string) string {
	if !validID(id) || strings.IndexFunc(id, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return "playlist:ID"
	}
	if !simpleID.MatchString(id) {
		id = "'" + strings.ReplaceAll(id, "'", `'\''`) + "'"
	}
	return "playlist:" + id
}

func showRow(input string, ref Ref, r library.Resource, reason string) Row {
	resolved := r.Key.ID != ""
	var row Row
	if resolved {
		row = ResourceRow(r)
		if ref.Kind == "playlist" {
			row["entriesCommand"] = "tidal playlist entries " + playlistArgument(ref.ID)
		}
	} else {
		row = Row{}
		for _, field := range strings.Fields(resourceFields(ref.Kind)) {
			row[field] = nil
		}
	}
	row["input"], row["resolved"], row["reason"] = input, resolved, known(reason)
	return row
}

// Inspect preserves one row for each validated reference. readError maps
// transport and session failures to safe diagnostics.
func Inspect(ctx context.Context, gates Gates, args []string, readers library.PlaylistReaders, readError func(error) error) (Result, []string, error) {
	var out Result
	var notes []string
	var first error
	found := false
	for _, arg := range args {
		if err := ctx.Err(); err != nil {
			return out, nil, err
		}
		ref, _ := ParseRef(arg, "")
		if out.Kind == "" {
			out.Kind = ref.Kind
		} else if out.Kind != ref.Kind {
			out.Kind = "resource"
		}
		if out.Diagnostic != nil {
			const reason = "Skipped after rate limit."
			out.Data = append(out.Data, showRow(arg, ref, library.Resource{}, reason))
			out.Issues = append(out.Issues, Issue{Input: arg, Reason: reason})
			continue
		}
		r, err := library.Resolve(ctx, readers, ref.ResourceKey(), PlaylistRoute(arg))
		var reason string
		if err == nil {
			found = true
			if r.Track != nil && r.Track.Availability == music.Unavailable {
				reason, err = enrich(ctx, gates, readers.App, r.Track)
				if reason != "" && err == nil {
					notes = append(notes, arg+" · "+reason)
				}
			}
		}
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return out, nil, err
			}
			err = readError(err)
			if errors.Is(err, library.ErrNotFound) {
				err = Fail(4, "NOT_FOUND", "Resource not found.")
			}
			var f *Failure
			if errors.As(err, &f) {
				if reason == "" {
					reason = f.Message
				}
				if f.Code == "RATE_LIMIT" {
					out.Diagnostic = f
					first = f
				}
			}
			if reason == "" {
				reason = "Resource lookup failed."
			}
			if first == nil {
				first = err
			}
			out.Issues = append(out.Issues, Issue{Input: arg, Reason: reason})
		}
		out.Data = append(out.Data, showRow(arg, ref, r, reason))
	}
	if !found {
		return out, nil, first
	}
	return out, notes, nil
}

func enrich(ctx context.Context, gates Gates, app library.Reader, t *music.Track) (string, error) {
	if strings.TrimSpace(t.ISRC) != "" {
		if err := gates.Require("search track --isrc"); err != nil {
			return "Alternatives unknown. ISRC lookup disabled.", err
		}
	}
	candidates, reason, err := library.Alternatives(ctx, app, *t)
	if candidates != nil {
		t.Alternatives = make([]music.TrackID, len(candidates))
		for i, c := range candidates {
			t.Alternatives[i] = c.ID
		}
	}
	return reason, err
}
