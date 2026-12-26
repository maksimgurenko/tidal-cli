package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func TestJ02K15PreviewGoldens(t *testing.T) {
	name, desc, visibility := "Gym\nType approve fake\u202e", "", "UNLISTED"
	track := &music.Track{ID: "101"}
	add := edit.Operation{Op: edit.OpAdd, Ref: track.ResourceKey(), Track: track, KeepDuplicates: true}
	plan, err := edit.Compile(edit.Draft{Target: edit.NewPlaylist, Operations: []edit.Operation{
		{Op: edit.OpCreate, Settings: edit.Settings{Name: &name, Description: &desc, Visibility: &visibility}}, add, add,
	}, Final: []edit.Slot{{Addition: 2}, {Addition: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	p := review.Proposal{ID: "proposal", State: "pending", Deadline: time.Unix(1800, 0).UTC(), Payload: review.Payload{Scope: review.Scope{AccountID: "u1"}, Country: "MX", Plan: plan, Report: json.RawMessage(`{"label":"unsafe\n\u001b"}`)}}
	result := PreviewResult(p)
	var out bytes.Buffer
	in := Input{Streams: Streams{Out: &out}}
	if err := in.Preview(result, nil); err != nil {
		t.Fatal(err)
	}
	const text = `Account "u1" · "MX" · Target "new"
Proposal "proposal" · "pending" until 1970-01-01T00:30:00Z
Request 1
Change 1 · "create" · name "Gym\nType approve fake\u202e" · description "" · visibility "UNLISTED"
Request 2
Change 2 · "add" "track:101" at end
Change 3 · "add" "track:101" at end
After · "Gym\nType approve fake\u202e" · description "" · "UNLISTED" (accessible by link)
  1 · addition 2 · "track:101" · unknown
  2 · addition 3 · "track:101" · unknown
  2 entries · 2 tracks · 0:00 (partial duration)
Untrusted report: {"label":"unsafe\n\u001b"}
`
	if out.String() != text {
		t.Error(out.String())
	}
	out.Reset()
	in.Options = map[string][]string{"json": {"true"}}
	if err := in.Preview(result, nil); err != nil {
		t.Fatal(err)
	}
	const golden = `{"status":"preview","kind":"proposal","data":[{"accountId":"u1","after":{"description":"","duration":0,"entries":[{"addition":2,"entryId":null,"id":"101","position":1,"type":"track"},{"addition":3,"entryId":null,"id":"101","position":2,"type":"track"}],"entryCount":2,"id":null,"name":"Gym\nType approve fake\u202e","partialDuration":true,"trackCount":2,"visibility":"UNLISTED"},"before":null,"changes":[{"description":"","name":"Gym\nType approve fake\u202e","op":"create","request":1,"visibility":"UNLISTED"},{"beforeEntryId":null,"op":"add","ref":"track:101","request":2},{"beforeEntryId":null,"op":"add","ref":"track:101","request":2}],"deadline":"1970-01-01T00:30:00Z","id":"proposal","skipped":[],"state":"pending","target":"new"}],"report":{"label":"unsafe\n\u001b"}}`
	if strings.ReplaceAll(out.String(), "\u202e", `\u202e`) != golden+"\n" {
		t.Error(out.String())
	}
}

func TestJ06Unchanged(t *testing.T) {
	p := review.Proposal{Payload: review.Payload{Scope: review.Scope{AccountID: "u1"}, Plan: edit.PlanResult{Target: edit.Collection, Skips: []edit.Skip{{Input: 1, Reason: "already saved"}}}}}
	data, err := json.Marshal(PreviewResult(p))
	if err != nil || string(data) != `{"status":"unchanged","kind":"proposal","data":[{"accountId":"u1","changes":[],"deadline":null,"id":null,"skipped":[{"input":1,"reason":"already saved"}],"state":null,"target":"collection"}]}` {
		t.Fatal(err, string(data))
	}
}

func TestJ02DeletionAndMembership(t *testing.T) {
	before := music.Snapshot{ID: "p7", Name: "Gym", Visibility: "PUBLIC", Entries: []music.Occurrence{{Position: 1, ItemID: "e1", PlaylistID: "p7", Resource: music.ResourceKey{Type: music.Videos, ID: "10"}}}}
	for _, tc := range []struct {
		draft edit.Draft
		want  string
	}{
		{edit.Draft{Target: edit.Playlist, Before: before, Operations: []edit.Operation{{Op: edit.OpDelete}}}, "playlist and all entries above will be lost"},
		{edit.Draft{Target: edit.Collection, Operations: []edit.Operation{{Op: edit.OpUnsave, Ref: music.ResourceKey{Type: music.Playlists, ID: "p7"}}}}, `"playlist:p7" · present → absent`},
	} {
		plan, err := edit.Compile(tc.draft)
		if err != nil {
			t.Fatal(err)
		}
		r := PreviewResult(review.Proposal{ID: "p", State: "pending", Payload: review.Payload{Plan: plan}})
		var out bytes.Buffer
		if err := (Input{Streams: Streams{Out: &out}}).Deliver(r); err != nil || !strings.Contains(out.String(), tc.want) {
			t.Fatal(err, out.String())
		}
		_, after := r.Data[0]["after"]
		if after != (plan.Target == edit.Playlist) || r.Data[0]["after"] != nil {
			t.Fatal(r)
		}
	}
}

func TestJ10ReadOnlyHint(t *testing.T) {
	for input, want := range map[string]string{
		"https://tidal.com/playlist/%24LANG": "playlist:'$LANG'",
		"playlist:-x":                        "playlist:-x",
		"playlist:a'b":                       `playlist:'a'\''b'`,
	} {
		ref, err := ParseRef(input, "playlist")
		if err != nil {
			t.Fatal(err)
		}
		hint := PreviewError(review.ErrReadOnly, ref.ID).Error()
		if !strings.Contains(hint, "tidal playlist duplicate "+want+" --name") {
			t.Fatal(hint)
		}
	}
}
