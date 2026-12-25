package cli

import (
	"cmp"
	"strings"

	"tidal-cli/internal/library"
	"tidal-cli/internal/music"
)

func (i Input) PageOptions() library.Options {
	return library.Options{Limit: i.Int("limit"), Cursor: i.Value("cursor"), All: i.Has("all")}
}

func ResourceRow(r library.Resource) Row {
	if r.Track != nil {
		row := TrackRow(*r.Track)
		if r.MixID != "" {
			row["mixId"] = r.MixID
		}
		return row
	}
	row := Row{"type": strings.TrimSuffix(r.Key.Type, "s"), "id": known(r.Key.ID), "link": known(r.Link)}
	switch r.Key.Type {
	case music.Artists:
		row["name"] = known(r.Name)
	case music.Albums:
		row["title"], row["edition"], row["releaseDate"] = known(r.Title), known(r.Edition), known(r.ReleaseDate)
		row["artists"], row["artistIds"] = artistFields(r.Artists)
	case music.Playlists:
		row["name"], row["description"] = known(r.Name), r.Description
		row["owner"], row["ownerId"] = known(r.Owner), known(r.OwnerID)
		row["playlistType"], row["visibility"] = known(r.PlaylistType), known(r.Visibility)
		row["trackCount"], row["entryCount"] = r.TrackCount, r.EntryCount
		row["duration"] = nil
		if r.Duration != nil {
			row["duration"] = r.Duration.Seconds()
		}
	}
	return row
}

func suggestionRow(r library.Resource) Row {
	var ref any
	if r.Key.ID != "" {
		ref = strings.TrimSuffix(r.Key.Type, "s") + ":" + r.Key.ID
	}
	return Row{"text": known(cmp.Or(r.Suggestion, r.Name, r.Title)), "ref": ref}
}

func PageResult(kind string, result library.Result) Result {
	out := Result{Kind: kind, Page: &Page{Complete: result.Complete}}
	if result.Next != "" {
		out.Page.Next = &result.Next
	}
	for _, issue := range result.Issues {
		out.Issues = append(out.Issues, Issue{Input: issue.Input, Reason: issue.Reason})
	}
	render := ResourceRow
	switch kind {
	case "mix":
		render = mixRow
	case "suggestion":
		render = suggestionRow
	case "entry":
		render = entryRow
	}
	for _, r := range result.Rows {
		row := render(r)
		addDiscoveryFields(row, r)
		out.Data = append(out.Data, row)
	}
	return out
}
