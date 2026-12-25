package tidal

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"tidal-cli/internal/edit"
	"tidal-cli/internal/music"
	"tidal-cli/internal/review"
)

func TestMoveWire(t *testing.T) {
	w := NewWriter("http://127.0.0.1", func(*http.Request, string) error { return nil })
	video := edit.Change{Operation: edit.Operation{Op: edit.OpMove, Ref: music.ResourceKey{Type: music.Videos, ID: "42"}, EntryID: "v2", BeforeEntryID: "a1"}}
	prepared, err := w.Prepare("p7", []edit.Change{video})
	if err != nil {
		t.Fatal(err)
	}
	got := prepared.Request()
	if got.Method != "PATCH" || got.Path != "/v2/playlists/p7/relationships/items" || got.Query != "" || got.Key == "" || got.Body != `{"data":[{"id":"42","type":"videos","meta":{"itemId":"v2"}}],"meta":{"positionBefore":"a1"}}` {
		t.Fatal(got)
	}
	long := music.ItemID(strings.Repeat("a", 37))
	for _, pair := range [][2]music.ItemID{{"", "a1"}, {"v2", "v2"}, {long, "a1"}, {"v2", long}} {
		invalid := video
		invalid.EntryID, invalid.BeforeEntryID = pair[0], pair[1]
		if _, err := w.Prepare("p7", []edit.Change{invalid}); !errors.Is(err, review.ErrUnusable) {
			t.Fatal(pair, err)
		}
	}
	if _, err := w.Prepare("p7", []edit.Change{video, video}); !errors.Is(err, review.ErrUnusable) {
		t.Fatal(err)
	}
}
