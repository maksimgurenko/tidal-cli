package session

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestSignWrite(t *testing.T) {
	now := time.Unix(100, 0)
	tr := personalTransport{
		s:      &Personal{Now: func() time.Time { return now }},
		me:     Identity{Grants: []string{"playlists.read", "playlists.write"}},
		origin: &url.URL{Scheme: "http", Host: "127.0.0.1:1234"},
		token:  "fake", expiry: now.Add(time.Minute),
	}
	for _, tc := range []struct {
		target, grant string
		ok, expired   bool
	}{
		{"http://127.0.0.1:1234/v2/a", "playlists.write", true, false},
		{"http://127.0.0.1:1235/v2/a", "playlists.write", false, false},
		{"http://127.0.0.1:1234/v2/a", "collection.write", false, false},
		{"http://127.0.0.1:1234/v2/a", "playlists.read", false, false},
		{"http://127.0.0.1:1234/v2/a", "playlists.write", false, true},
	} {
		r, err := http.NewRequest("DELETE", tc.target, nil)
		if err != nil {
			t.Fatal(err)
		}
		now = tr.expiry.Add(-time.Minute)
		if tc.expired {
			now = tr.expiry
		}
		if err := tr.signWrite(r, tc.grant); (err == nil) != tc.ok || (r.Header.Get("Authorization") != "") != tc.ok {
			t.Fatal(tc, err)
		}
	}
}
