package tidal

import (
	"testing"

	"tidal-cli/internal/edit"
)

func TestE02E15DetailsWire(t *testing.T) {
	w := writer{}
	for _, tc := range []struct {
		op           edit.Op
		settings     edit.Settings
		method, body string
	}{
		{edit.OpEdit, edit.Settings{Description: new("")}, "PATCH", `{"data":{"attributes":{"description":""},"id":"p7","type":"playlists"}}`},
		{edit.OpEdit, edit.Settings{Name: new("Run"), Visibility: new("PUBLIC")}, "PATCH", `{"data":{"attributes":{"name":"Run","accessType":"PUBLIC"},"id":"p7","type":"playlists"}}`},
		{edit.OpDelete, edit.Settings{}, "DELETE", ""},
	} {
		p, err := w.prepareDetails("p7", []edit.Change{{Operation: edit.Operation{Op: tc.op, Settings: tc.settings}}})
		if err != nil {
			t.Fatal(err)
		}
		r := p.Request()
		if r.Path != "/v2/playlists/p7" || r.Query != "" || r.Key == "" || r.Method != tc.method || r.Body != tc.body {
			t.Fatal(r)
		}
	}
}
