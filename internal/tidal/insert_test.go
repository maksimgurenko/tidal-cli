package tidal

import (
	"strings"
	"testing"
	"tidal-cli/internal/review"
)

func TestJ14InsertionEvidence(t *testing.T) {
	r, err := playlistReply("/v2/playlists/p7/relationships/items", strings.NewReader(`{"data":[{"id":"101","type":"tracks","meta":{"itemId":"x"}}],"meta":{"skipped":[{"id":"102","type":"tracks","reason":"NOT_FOUND"}]}}`), review.Response{Status: 200})
	if err != nil || len(r.Added) != 1 || r.Added[0].ItemID != "x" || len(r.Skipped) != 1 || r.Skipped[0].Ref.ID != "102" || r.Skipped[0].Reason != "NOT_FOUND" {
		t.Fatal(r, err)
	}
}

func TestJ15CreationIdentity(t *testing.T) {
	for _, body := range []string{"", `{"data":{"type":"playlists"}}`, `{"data":{"type":"tracks","id":"101"}}`, `{"data":{"type":"playlists","id":".."}}`, `{"data":{"type":"playlists","id":"x"}}{}`} {
		r, err := playlistReply("/v2/playlists", strings.NewReader(body), review.Response{Status: 201})
		if err == nil || r.Creation != nil {
			t.Fatal(r, err)
		}
	}
}
