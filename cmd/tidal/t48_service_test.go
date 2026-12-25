package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Each profile gets its own T44 journal verifier and sessions. Only remote
// playlist state is shared. Entries are changed by decoding actual wire data.
type disposable struct {
	sync.Mutex
	name, description, visibility string
	entries                       []removalItem
	issued, pageSize              int
}

type editRecorder struct {
	catalogFixture
	*disposable
	sessions                sessionCounts
	reads, rights, complete int
	pages, writes           []string
}

func (s *disposable) editor(t *testing.T) *editRecorder {
	f := &editRecorder{disposable: s}
	rt := countedPersonalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		if !f.serve(w, r) {
			t.Error("unexpected disposable request", r.Method, r.URL)
			w.WriteHeader(400)
		}
	}, &f.sessions, "playlists.read", "playlists.write", "collection.read")
	f.catalogFixture = catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
	return f
}

func (f *editRecorder) serve(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	const target = "/v2/playlists/p7"
	const items = "/relationships/items"
	if r.Method == "GET" {
		f.reads++
		if strings.HasPrefix(path, "/v2/tracks/") {
			if r.Header.Get("Authorization") != "Bearer "+fakeAppToken || r.URL.Query().Get("countryCode") != "MX" {
				return false
			}
			id, _, similar := strings.Cut(strings.TrimPrefix(path, "/v2/tracks/"), "/relationships/similarTracks")
			if similar {
				fmt.Fprintf(w, `{"data":[{"type":"tracks","id":"104"}],"included":[%s,%s]}`, refreshTrack("104"), refreshRule)
			} else {
				fmt.Fprintf(w, `{"data":%s,"included":[%s]}`, refreshTrack(id), refreshRule)
			}
			return true
		}
		if r.Header.Get("Authorization") != "Bearer "+fixtureUserToken && !(strings.HasPrefix(path, "/v2/playlists/") && r.Header.Get("Authorization") == "Bearer "+fakeAppToken) {
			return false
		}
		switch path {
		case "/v2/userCollectionTracks/me/relationships/items":
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"101"}]}`)
		case "/v2/playlists":
			if r.URL.Query().Get("filter[owners.id]") != "me" || f.name != "" {
				return false
			}
			fmt.Fprint(w, `{"data":[]}`)
		case target, "/v2/playlists/p8", "/v2/playlists/p9":
			id, name, desc, access := strings.TrimPrefix(path, "/v2/playlists/"), "Source", "", "UNLISTED"
			if path == target {
				if f.name == "" {
					return false
				}
				f.rights++
				id, name, desc, access = "p7", f.name, f.description, f.visibility
			}
			fmt.Fprintf(w, `{"data":{"id":%q,"type":"playlists","attributes":{"name":%q,"description":%q,"accessType":%q},"relationships":{"owners":{"data":[{"id":"u1","type":"users"}]}}}}`, id, name, desc, access)
		case "/v2/playlists/p9" + items:
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"105","meta":{"itemId":"other"}}]}`)
		case "/v2/playlists/p8" + items:
			fmt.Fprint(w, `{"data":[{"type":"tracks","id":"103","meta":{"itemId":"source"}}]}`)
		case target + items:
			start := 0
			if c := r.URL.Query().Get("page[cursor]"); c != "" {
				n, err := strconv.Atoi(c)
				if err != nil || n <= 0 || n >= len(f.entries) {
					return false
				}
				start = n
			}
			end := min(start+f.pageSize, len(f.entries))
			var data, included []string
			for _, e := range f.entries[start:end] {
				data = append(data, fmt.Sprintf(`{"type":"tracks","id":%q,"meta":{"itemId":%q}}`, e.track, e.entry))
				included = append(included, fmt.Sprintf(`{"type":"tracks","id":%q,"attributes":{"title":%q}}`, e.track, e.track))
			}
			f.pages = append(f.pages, itemOrder(f.entries[start:end]))
			next := ""
			if end < len(f.entries) {
				next = fmt.Sprintf(`,"links":{"next":"?page[cursor]=%d"}`, end)
			} else {
				f.complete++
			}
			fmt.Fprintf(w, `{"data":[%s],"included":[%s]%s}`, strings.Join(data, ","), strings.Join(included, ","), next)
		default:
			return false
		}
		return true
	}
	if r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || (path != "/v2/playlists" && (f.rights == 0 || f.complete == 0)) {
		return false
	}
	f.rights, f.complete = 0, 0
	f.writes = append(f.writes, r.Method+" "+path)
	switch r.Method + " " + path {
	case "POST /v2/playlists", "PATCH " + target:
		var doc struct {
			Data struct {
				Attributes struct{ Name, Description, AccessType string }
			}
		}
		if json.NewDecoder(r.Body).Decode(&doc) != nil {
			return false
		}
		a := doc.Data.Attributes
		if a.Name != "" {
			f.name = a.Name
		}
		if a.AccessType != "" {
			f.visibility = a.AccessType
		}
		f.description = a.Description
		if r.Method == "POST" {
			w.WriteHeader(201)
			fmt.Fprint(w, `{"data":{"type":"playlists","id":"p7"}}`)
			return true
		}
	case "DELETE " + target:
		f.name = ""
		f.entries = nil
	case "PATCH " + target + items, "POST " + target + items, "DELETE " + target + items:
		var doc struct {
			Data []struct {
				ID, Type string
				Meta     struct{ ItemID string }
			}
			Meta struct{ PositionBefore string }
		}
		if json.NewDecoder(r.Body).Decode(&doc) != nil || len(doc.Data) == 0 {
			return false
		}
		if r.Method == "PATCH" && len(doc.Data) != 1 {
			return false
		}
		var added []string
		for _, row := range doc.Data {
			if row.Type != "tracks" {
				return false
			}
			e := removalItem{row.ID, row.Meta.ItemID}
			if r.Method == "POST" {
				f.issued++
				e.entry = fmt.Sprintf("slot-%d", f.issued)
				added = append(added, fmt.Sprintf(`{"type":"tracks","id":%q,"meta":{"itemId":%q}}`, e.track, e.entry))
			} else {
				i := slices.Index(f.entries, e)
				if i < 0 {
					return false
				}
				f.entries = slices.Delete(f.entries, i, i+1)
				if r.Method == "DELETE" {
					continue
				}
			}
			pos := len(f.entries)
			if a := doc.Meta.PositionBefore; a != "" {
				pos = slices.IndexFunc(f.entries, func(v removalItem) bool { return v.entry == a })
				if pos < 0 {
					return false
				}
			}
			f.entries = slices.Insert(f.entries, pos, e)
		}
		if r.Method == "POST" {
			fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(added, ","))
			return true
		}
	default:
		return false
	}
	w.WriteHeader(204)
	return true
}

func itemOrder(items []removalItem) string {
	var order []string
	for _, e := range items {
		order = append(order, e.track+"/"+e.entry)
	}
	return strings.Join(order, " ")
}
