package tidal

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"tidal-cli/internal/library"
)

func TestA02A08B02FilteredSearch(t *testing.T) {
	versions := []string{"Studio", "Live", "Remastered", "Extended"}
	r, calls := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		start, end, next := 0, 9, "b"
		switch q.Get("page[cursor]") {
		case "":
			if r.URL.Path != "/v2/searchResults" || q.Get("filter[query]") != "Run" {
				t.Error("missing initial search")
			}
		case "b":
			start, end, next = 9, 17, "c"
		case "c":
			start, end, next = 17, 33, ""
		default:
			t.Error("unexpected cursor")
		}
		if start > 0 && (r.URL.Path != "/v2/searchResults/q/relationships/tracks" || q.Has("filter[query]")) {
			t.Error("unexpected continuation")
		}
		type obj = map[string]any
		other := obj{"type": "artists", "id": "9"}
		ida := obj{"type": "artists", "id": "7"}
		included := []obj{
			{"type": "artists", "id": "9", "attributes": obj{"name": "Ida Vale Band"}},
			{"type": "artists", "id": "7", "attributes": obj{"name": "Ida Vale"}},
		}
		var ids []obj
		for i := start; i < end; i++ {
			id := fmt.Sprint(i)
			credits := []obj{other}
			if i%4 != 0 {
				credits = append(credits, ida)
			}
			ids = append(ids, obj{"type": "tracks", "id": id})
			included = append(included, obj{"type": "tracks", "id": id, "attributes": obj{"title": "Run", "version": versions[i%4], "duration": fmt.Sprintf("PT%dS", 180+i)}, "relationships": obj{"artists": obj{"data": credits}}})
		}
		doc := obj{"data": ids}
		if next != "" {
			doc["links"] = obj{"next": "?page[cursor]=" + next}
		}
		if start == 0 {
			doc = obj{"data": []obj{{"type": "searchResults", "id": "q", "relationships": obj{"tracks": doc}}}}
		}
		doc["included"] = included
		if err := json.NewEncoder(w).Encode(doc); err != nil {
			t.Error(err)
		}
	})
	find := func(artist string, opt library.Options) library.Result {
		t.Helper()
		res, err := library.Search(t.Context(), r, "track", "Run", artist, opt)
		if err != nil || !res.Complete {
			t.Fatal(err)
		}
		return res
	}
	first := find("ida VALE", library.Options{})
	if len(first.Rows) != 20 || first.Next == "" || calls.Load() != 3 {
		t.Fatal(len(first.Rows), calls.Load())
	}
	_, err := library.Search(t.Context(), r, "track", "Run", "Ida", library.Options{Cursor: first.Next})
	if !errors.Is(err, library.ErrCursor) || calls.Load() != 3 {
		t.Fatal(err)
	}
	rest := find("ida VALE", library.Options{Cursor: first.Next})
	if rest.Next != "" || len(rest.Rows) != 4 || calls.Load() != 4 {
		t.Fatal(len(rest.Rows), calls.Load())
	}
	all := find("ida VALE", library.Options{All: true})
	if !reflect.DeepEqual(append(first.Rows, rest.Rows...), all.Rows) {
		t.Fatal("page mismatch")
	}
	for _, row := range all.Rows {
		if (row.Position-1)%4 == 0 {
			t.Fatal("partial name matched")
		}
	}
	plain := find("", library.Options{All: true})
	if len(plain.Rows) != 33 {
		t.Fatal(len(plain.Rows))
	}
	for i, row := range plain.Rows {
		if row.Key.ID != fmt.Sprint(i) || row.Track.Version != versions[i%4] || *row.Track.Duration != time.Duration(180+i)*time.Second {
			t.Fatal(i, row)
		}
	}
}
