package session

import "testing"

func TestK13App(t *testing.T) {
	a := App{ClientID: "demo", Country: "MX"}
	if !a.Valid() {
		t.Fatal("redirect should be optional")
	}
	a.Redirect = "http://127.0.0.1:8765/callback"
	if !a.Valid() {
		t.Fatal("valid redirect rejected")
	}
	for _, country := range []string{"", "mx", "ZZ", "EU", "USA"} {
		b := a
		b.Country = country
		if b.Valid() {
			t.Error(country)
		}
	}
	for _, id := range []string{"", "  ", "id\n"} {
		b := a
		b.ClientID = id
		if b.Valid() {
			t.Error(id)
		}
	}
	for _, redirect := range []string{"http://localhost:8765/callback", "http://[::1]:8765/callback", "https://127.0.0.1:8765/callback", "http://127.0.0.1:0/callback", "http://127.0.0.1:65536/callback", "http://127.0.0.1/callback", "http://127.0.0.1:80", "http://127.0.0.1:80/callback?x", "http://127.0.0.1:80/callback#", "http://127.0.0.1:80@evil:80/callback"} {
		a.Redirect = redirect
		if a.Valid() {
			t.Error(redirect)
		}
	}
}
