package tidal

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"tidal-cli/internal/review"
)

func TestT44Unauthorized(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unauthorized dispatch", r.Method) }))
	defer api.Close()
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		p := prepared{writer{api.URL, func(*http.Request, string) error { return nil }}, review.Request{Method: method, Path: "/v2/playlists/p7", Key: "key"}}
		if _, err := p.Send(t.Context(), review.AuthorizedStep{}); !errors.Is(err, review.ErrUnusable) {
			t.Fatal(method, err)
		}
	}
}
